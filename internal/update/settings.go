package update

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"navtex/internal/atomicfile"
)

// The settings and lists of the data folder are its top-level .json and .txt files (settings.json, the station table, the
// priority list, presets, ...); the message log (messages.db) is backed up by the store.

func settingsFiles(dir string) []string {
	var out []string
	for _, pat := range []string{"*.json", "*.txt"} {
		m, _ := filepath.Glob(filepath.Join(dir, pat))
		out = append(out, m...)
	}
	return out
}

// backupPrefix names the folder of a backup made before upgrading from version.
func backupPrefix(version string) string { return "before-upgrade-from-v" + version + "-" }

// BackupSettings copies the settings and lists of the data folder into backups/before-upgrade-from-v<version>-<time>,
// and returns that folder's name.
func BackupSettings(dataDir, version string) (string, error) {
	name := backupPrefix(version) + time.Now().UTC().Format("20060102T150405Z")
	dst := filepath.Join(dataDir, "backups", name)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", err
	}
	for _, f := range settingsFiles(dataDir) {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		if err := atomicfile.Write(filepath.Join(dst, filepath.Base(f)), b, 0o644); err != nil {
			return "", err
		}
	}
	return name, nil
}

// RestoreSettings puts back the settings and lists saved by the latest BackupSettings for version (the one being gone
// back to): a newer version may have added options that the older one does not accept. It returns the backup's name.
func RestoreSettings(dataDir, version string) (string, error) {
	m, _ := filepath.Glob(filepath.Join(dataDir, "backups", backupPrefix(version)+"*"))
	if len(m) == 0 {
		return "", fmt.Errorf("no settings were saved when v%s was upgraded", version)
	}
	sort.Strings(m) // (the time is in the name)
	src := m[len(m)-1]
	files := settingsFiles(src)
	if len(files) == 0 {
		return "", errors.New(filepath.Base(src) + " is empty")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		if err := atomicfile.Write(filepath.Join(dataDir, filepath.Base(f)), b, 0o644); err != nil {
			return "", err
		}
	}
	return filepath.Base(src), nil
}

// RollbackAll goes back to the kept previous program and the settings saved when it was upgraded. current is the
// version running (or installed) now. It returns the version gone back to.
func RollbackAll(exe, dataDir, current string) (string, error) {
	vb, _ := os.ReadFile(PreviousVersion(exe))
	back := strings.TrimSpace(string(vb))
	if back == "" {
		return "", errors.New("there is no previous version to go back to")
	}
	if _, err := os.Stat(Previous(exe)); err != nil {
		return "", errors.New("there is no previous version to go back to")
	}
	if _, err := RestoreSettings(dataDir, back); err != nil {
		return "", err
	}
	return Rollback(exe, current)
}
