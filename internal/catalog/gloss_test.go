package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"navtex/internal/store"
)

func TestGlossary(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.Open(dir)
	defer st.Close()
	c, err := Open(dir, st)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetGloss(" 宗谷海峡 ", "Soya Strait"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetGloss("abc", "first\nsecond"); err != nil {
		t.Fatal(err)
	}
	// reopened: the meanings are still there (letters in capitals, one line)
	st.Close()
	st2, _ := store.Open(dir)
	defer st2.Close()
	c2, err := Open(dir, st2)
	if err != nil {
		t.Fatal(err)
	}
	g := c2.Glossary()
	if g["宗谷海峡"] != "Soya Strait" || g["ABC"] != "first second" {
		t.Errorf("own meanings missing: %q %q", g["宗谷海峡"], g["ABC"])
	}
	if g["三亚海岸电台"] != "SANYA COAST RADIO" || g["門司ナブテックス"] != "MOJI NAVTEX" {
		t.Errorf("the shipped glossary is missing: %q %q", g["三亚海岸电台"], g["門司ナブテックス"])
	}
	if err := c2.SetGloss("abc", "  "); err != nil || c2.Glossary()["ABC"] != "" {
		t.Errorf("empty text should remove the entry: %v %q", err, c2.Glossary()["ABC"])
	}
	if c2.SetGloss("", "x") == nil {
		t.Error("an empty keyword is refused")
	}
}

// The operator's glossary is laid over the shipped one: an entry replaces a shipped meaning, an empty text hides it, and the file
// holds only what differs from the shipped glossary.
func TestGlossaryOverShipped(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.Open(dir)
	defer st.Close()
	c, err := Open(dir, st)
	if err != nil {
		t.Fatal(err)
	}
	if c.SetGloss("黄海", "Yellow Sea") != nil || c.SetGloss("渤海", "") != nil || c.SetGloss("海南", "HAINAN") != nil {
		t.Fatal("SetGloss failed")
	}
	g := c.Glossary()
	if g["黄海"] != "Yellow Sea" {
		t.Errorf("黄海 = %q, want the operator's meaning", g["黄海"])
	}
	if _, ok := g["渤海"]; ok {
		t.Error("渤海 should be hidden")
	}
	if g["海南"] != "HAINAN" || g["辽宁"] != "LIAONING" {
		t.Errorf("shipped meanings lost: %q %q", g["海南"], g["辽宁"])
	}
	b, err := os.ReadFile(filepath.Join(dir, GlossFileName))
	if err != nil {
		t.Fatal(err)
	}
	var f glossFile
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Gloss) != 2 || f.Gloss["黄海"] != "Yellow Sea" || f.Gloss["渤海"] != "" {
		t.Errorf("the file should hold the two differences only, got %v", f.Gloss)
	}
	// putting the shipped meaning back leaves nothing in the file for it
	if err := c.SetGloss("黄海", "YELLOW SEA"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(dir, GlossFileName))
	f = glossFile{}
	json.Unmarshal(b, &f)
	if _, ok := f.Gloss["黄海"]; ok || len(f.Gloss) != 1 {
		t.Errorf("after restoring the shipped meaning the file holds %v", f.Gloss)
	}
}

// Every keyword of the 424 and 486 kHz stations of the shipped table has a shipped English meaning, and the Japanese stations
// ship their keywords.
func TestShippedKeywordsHaveMeanings(t *testing.T) {
	ship, _ := shipped()
	gl := shippedGloss()
	jp := 0
	for _, s := range ship.Stations {
		if s.FreqKHz != 424 && s.FreqKHz != 486 {
			continue
		}
		if s.FreqKHz == 424 && s.CountryCode == "JPN" || s.FreqKHz == 424 && s.CountryCode == "RYI" {
			jp += len(s.GID) + len(s.UID)
		}
		for _, k := range append(append([]string{}, s.GID...), s.UID...) {
			if gl[glossKey(k)] == "" {
				t.Errorf("%s (%s): no shipped meaning for %q", s.Callsign, s.Name, k)
			}
		}
	}
	if jp < 50 {
		t.Errorf("the Japanese 424 kHz stations ship %d keywords, want 50 or more", jp)
	}
}
