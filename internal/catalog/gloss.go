package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// GlossFileName is the operator's glossary, inside the data directory: an English meaning for keywords (those of the
// Chinese and Japanese stations above all). It is a note for the reader; the identification does not use it. It is kept
// apart from the station overlay because it belongs to the keyword text, not to a station: a keyword of several stations
// has one meaning.
const GlossFileName = "navtexd_glossary.json"

type glossFile struct {
	Version int               `json:"version"`
	Gloss   map[string]string `json:"gloss"`
}

// glossKey is how a keyword is looked up: without blanks around it, in capitals (as the program compares keywords).
func glossKey(k string) string { return strings.ToUpper(strings.TrimSpace(k)) }

func (c *Catalog) loadGloss(dir string) error {
	c.glossPath = filepath.Join(dir, GlossFileName)
	c.gloss = map[string]string{}
	b, err := os.ReadFile(c.glossPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var f glossFile
	if err := json.Unmarshal(b, &f); err != nil {
		return fmt.Errorf("%s: %w", c.glossPath, err)
	}
	for k, v := range f.Gloss {
		if k = glossKey(k); k != "" && strings.TrimSpace(v) != "" {
			c.gloss[k] = strings.TrimSpace(v)
		}
	}
	return nil
}

// Glossary returns a copy of the glossary (keyword in capitals -> meaning).
func (c *Catalog) Glossary() map[string]string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]string, len(c.gloss))
	for k, v := range c.gloss {
		out[k] = v
	}
	return out
}

// SetGloss sets the meaning of a keyword; an empty text removes it.
func (c *Catalog) SetGloss(keyword, text string) error {
	k, text := glossKey(keyword), strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(text))
	if k == "" || utf8.RuneCountInString(k) > 300 {
		return fmt.Errorf("the keyword is empty or too long")
	}
	if utf8.RuneCountInString(text) > 300 {
		return fmt.Errorf("the meaning is longer than 300 characters")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gloss == nil {
		c.gloss = map[string]string{}
	}
	if text == "" {
		delete(c.gloss, k)
	} else {
		c.gloss[k] = text
	}
	b, err := json.MarshalIndent(glossFile{Version: 1, Gloss: c.gloss}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(c.glossPath+".tmp", append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(c.glossPath+".tmp", c.glossPath)
}
