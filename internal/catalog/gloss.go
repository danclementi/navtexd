package catalog

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

// GlossFileName is the operator's glossary, inside the data directory: an English meaning for keywords (those of the
// Chinese and Japanese stations above all). It is a note for the reader; the identification does not use it. It is kept
// apart from the station overlay because it belongs to the keyword text, not to a station: a keyword of several stations
// has one meaning.
//
// The program ships a glossary of its own, for the keywords of the 424 and 486 kHz stations (navtexd_glossary_default.json,
// compiled in). The operator's file is laid over it: an entry of the file replaces the shipped one, and an entry with an
// empty text hides it. So an upgrade brings new shipped meanings and keeps the operator's.
const GlossFileName = "navtexd_glossary.json"

//go:embed navtexd_glossary_default.json
var glossDefaultBytes []byte

var (
	glossDefaultOnce sync.Once
	glossDefault     map[string]string
)

// shippedGloss is the glossary shipped with the program (keyword in capitals -> meaning). It must not be changed.
func shippedGloss() map[string]string {
	glossDefaultOnce.Do(func() {
		glossDefault = map[string]string{}
		var f glossFile
		if json.Unmarshal(glossDefaultBytes, &f) != nil {
			return
		}
		for k, v := range f.Gloss {
			if k = glossKey(k); k != "" && strings.TrimSpace(v) != "" {
				glossDefault[k] = strings.TrimSpace(v)
			}
		}
	})
	return glossDefault
}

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
		if k = glossKey(k); k != "" {
			c.gloss[k] = strings.TrimSpace(v) // (an empty text hides the shipped meaning of the keyword)
		}
	}
	return nil
}

// Glossary returns a copy of the glossary (keyword in capitals -> meaning): the shipped one with the operator's laid over it.
func (c *Catalog) Glossary() map[string]string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	ship := shippedGloss()
	out := make(map[string]string, len(ship)+len(c.gloss))
	for k, v := range ship {
		out[k] = v
	}
	for k, v := range c.gloss {
		if v == "" {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	return out
}

// SetGloss sets the meaning of a keyword; an empty text removes it (a shipped meaning is hidden).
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
	ship := shippedGloss()
	switch {
	case text == "" && ship[k] != "":
		c.gloss[k] = "" // (hides the shipped meaning)
	case text == "":
		delete(c.gloss, k)
	default:
		c.gloss[k] = text
	}
	own := make(map[string]string, len(c.gloss)) // what the file holds: only what differs from the shipped glossary
	for kw, v := range c.gloss {
		if v != ship[kw] {
			own[kw] = v
		}
	}
	b, err := json.MarshalIndent(glossFile{Version: 1, Gloss: own}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(c.glossPath+".tmp", append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(c.glossPath+".tmp", c.glossPath)
}
