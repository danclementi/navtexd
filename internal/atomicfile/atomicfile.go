// Package atomicfile writes small files (settings, lists) so that a reader, or the next start after a crash or a power
// cut, finds either the old content or the new one, never a part of it.
package atomicfile

import (
	"os"
	"path/filepath"
	"time"
)

// Write writes data to path: to a new temporary file in the same folder first, flushed to the disk, which then replaces
// path. Each call has its own temporary file, so two writes at the same time cannot mix: the file holds one of them whole.
// On Windows the replacing can fail for a moment while a virus scanner or the search indexer has the file open, so it is
// tried again for about half a second; if it still fails, path is written directly (not atomic, but not lost either).
func Write(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, perm)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	for i := 0; i < 8; i++ {
		if err = os.Rename(tmp, path); err == nil {
			return nil
		}
		time.Sleep(time.Duration(i+1) * 15 * time.Millisecond)
	}
	defer os.Remove(tmp)
	if werr := os.WriteFile(path, data, perm); werr != nil {
		return err
	}
	return nil
}
