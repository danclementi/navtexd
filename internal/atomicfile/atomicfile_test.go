package atomicfile

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestWriteReplacesWhole(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	if err := Write(p, []byte("old content, rather long"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Errorf("content %q", b)
	}
	if left, _ := filepath.Glob(p + ".*.tmp"); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// Writers at the same time: the file holds one of the contents whole, never a mix.
func TestConcurrentWritesDoNotMix(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.json")
	var wg sync.WaitGroup
	want := map[string]bool{}
	for i := 0; i < 16; i++ {
		d := bytes.Repeat([]byte(fmt.Sprintf("%02d", i)), 20000)
		want[string(d)] = true
		wg.Add(1)
		go func() { defer wg.Done(); _ = Write(p, d, 0o644) }()
	}
	wg.Wait()
	b, err := os.ReadFile(p)
	if err != nil || !want[string(b)] {
		t.Fatalf("content is not one of the writes (len %d, err %v)", len(b), err)
	}
}
