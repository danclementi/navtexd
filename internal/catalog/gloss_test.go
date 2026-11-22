package catalog

import (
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
	if g["宗谷海峡"] != "Soya Strait" || g["ABC"] != "first second" || len(g) != 2 {
		t.Errorf("glossary = %v", g)
	}
	if err := c2.SetGloss("abc", "  "); err != nil || len(c2.Glossary()) != 1 {
		t.Errorf("empty text should remove the entry: %v %v", err, c2.Glossary())
	}
	if c2.SetGloss("", "x") == nil {
		t.Error("an empty keyword is refused")
	}
}
