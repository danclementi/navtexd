// Package update finds out whether a newer navtexd has been released on GitHub, and installs it: it downloads the package
// for this system, checks it against the release's signed SHA256SUMS file (sign.go), and puts the new program in place
// of the running one, keeping the running one for going back. Restarting is the caller's part.
package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// Repo is the GitHub repository the releases come from.
const Repo = "danclementi/navtexd"

// APIBase is GitHub's API (a test replaces it).
var APIBase = "https://api.github.com"

// Release is the latest published release.
type Release struct {
	Version   string            `json:"version"` // without the v: "0.13"
	Tag       string            `json:"tag"`
	URL       string            `json:"url"`   // the release page
	Notes     string            `json:"notes"` // its text (Markdown)
	Published time.Time         `json:"published"`
	Assets    map[string]string `json:"-"` // file name -> download URL
}

// Latest asks GitHub for the latest release (drafts and pre-releases are not offered).
func Latest(ctx context.Context, c *http.Client) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", APIBase+"/repos/"+Repo+"/releases/latest", nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "navtexd")
	resp, err := c.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Release{}, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var r struct {
		Tag     string    `json:"tag_name"`
		URL     string    `json:"html_url"`
		Body    string    `json:"body"`
		Pub     time.Time `json:"published_at"`
		Draft   bool      `json:"draft"`
		Pre     bool      `json:"prerelease"`
		Entries []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
		return Release{}, fmt.Errorf("GitHub's answer is not readable: %v", err)
	}
	if r.Draft || r.Pre || r.Tag == "" {
		return Release{}, errors.New("no published release")
	}
	rel := Release{Version: strings.TrimPrefix(r.Tag, "v"), Tag: r.Tag, URL: r.URL, Notes: r.Body, Published: r.Pub, Assets: map[string]string{}}
	for _, a := range r.Entries {
		rel.Assets[a.Name] = a.URL
	}
	return rel, nil
}

// Newer reports whether version a is newer than b ("0.13" > "0.12", "1.0" > "0.99", "0.12.1" > "0.12").
func Newer(a, b string) bool {
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// System is the operating system and processor a package is for.
type System struct{ OS, Arch, ARM string }

// This is the system the program runs on (ARM is the GOARM it was built with, "7" for the armv7 package).
func This() System {
	s := System{OS: runtime.GOOS, Arch: runtime.GOARCH}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, kv := range bi.Settings {
			if kv.Key == "GOARM" {
				s.ARM = kv.Value
			}
		}
	}
	return s
}

// PackageName is the release file for a system: navtexd-v0.13-windows.zip, navtexd-v0.13-linux-amd64.tar.gz, -arm64,
// -armv7. Second result false: no package is made for it.
func PackageName(version string, s System) (string, bool) {
	switch {
	case s.OS == "windows" && s.Arch == "amd64":
		return "navtexd-v" + version + "-windows.zip", true
	case s.OS == "linux" && (s.Arch == "amd64" || s.Arch == "arm64"):
		return "navtexd-v" + version + "-linux-" + s.Arch + ".tar.gz", true
	case s.OS == "linux" && s.Arch == "arm" && (s.ARM == "" || strings.HasPrefix(s.ARM, "7")):
		return "navtexd-v" + version + "-linux-armv7.tar.gz", true
	}
	return "", false
}

// SumsName is the checksum file of a release; its signature is SumsName + ".sig".
func SumsName(version string) string { return "SHA256SUMS-v" + version + ".txt" }

// ProgramName is the program's file name in a package.
func ProgramName(s System) string {
	if s.OS == "windows" {
		return "navtexd.exe"
	}
	return "navtexd"
}

const (
	maxSums    = 64 << 10
	maxPackage = 200 << 20
)

// Fetch downloads the release's package for system s and returns the program in it, after checking the signature of the
// release's sums file with pub and the package's SHA-256 against it. Nothing is written to disk.
func Fetch(ctx context.Context, c *http.Client, rel Release, pub ed25519.PublicKey, s System) ([]byte, error) {
	pkg, ok := PackageName(rel.Version, s)
	if !ok {
		return nil, fmt.Errorf("there is no package for %s/%s", s.OS, s.Arch)
	}
	get := func(name string, max int64) ([]byte, error) {
		u, ok := rel.Assets[name]
		if !ok {
			return nil, fmt.Errorf("the release has no %s", name)
		}
		req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "navtexd")
		resp, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("%s: %s", name, resp.Status)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
		if err != nil {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		if int64(len(b)) > max {
			return nil, fmt.Errorf("%s is too large", name)
		}
		return b, nil
	}
	sums, err := get(SumsName(rel.Version), maxSums)
	if err != nil {
		return nil, err
	}
	sig, err := get(SumsName(rel.Version)+".sig", maxSums)
	if err != nil {
		return nil, fmt.Errorf("the release is not signed (%v)", err)
	}
	if err := Verify(pub, sums, string(sig)); err != nil {
		return nil, fmt.Errorf("%s: %v", SumsName(rel.Version), err)
	}
	want := ""
	for _, line := range strings.Split(string(sums), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == pkg {
			want = strings.ToLower(f[0])
		}
	}
	if want == "" {
		return nil, fmt.Errorf("%s does not list %s", SumsName(rel.Version), pkg)
	}
	data, err := get(pkg, maxPackage)
	if err != nil {
		return nil, err
	}
	if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != want {
		return nil, fmt.Errorf("%s does not match its checksum (a damaged or changed download)", pkg)
	}
	return extract(pkg, data, ProgramName(s))
}

// extract takes the program out of a .zip or .tar.gz package.
func extract(pkg string, data []byte, name string) ([]byte, error) {
	if strings.HasSuffix(pkg, ".zip") {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, f := range z.File { // (at the top or in a folder)
			if path.Base(f.Name) == name && !f.FileInfo().IsDir() {
				r, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer r.Close()
				return io.ReadAll(io.LimitReader(r, maxPackage))
			}
		}
		return nil, fmt.Errorf("%s has no %s", pkg, name)
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	t := tar.NewReader(gz)
	for {
		h, err := t.Next()
		if err != nil {
			return nil, fmt.Errorf("%s has no %s", pkg, name)
		}
		if path.Base(h.Name) == name && h.Typeflag == tar.TypeReg {
			return io.ReadAll(io.LimitReader(t, maxPackage))
		}
	}
}

// Previous is the file the replaced program is kept in, and PreviousVersion the file that names its version.
func Previous(exe string) string        { return exe + ".old" }
func PreviousVersion(exe string) string { return exe + ".old.version" }

// Writable reports why the program file cannot be replaced, or nil when it can: the folder must be writable by the user
// the program runs as.
func Writable(exe string) error {
	f, err := os.CreateTemp(filepath.Dir(exe), ".navtexd-update-*")
	if err != nil {
		return fmt.Errorf("the program's folder %s is not writable by this user (%v)", filepath.Dir(exe), err)
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return nil
}

// Install puts prog in place of the program file exe. The running program is kept as Previous(exe), with its version in
// PreviousVersion(exe), replacing an older one kept there. A running program file can be renamed (also on Windows), so
// the running copy goes on until it is restarted.
func Install(exe string, prog []byte, running string) error {
	tmp := exe + ".new"
	if err := os.WriteFile(tmp, prog, 0o755); err != nil {
		return err
	}
	if f, err := os.Open(tmp); err == nil {
		f.Sync()
		f.Close()
	}
	old := Previous(exe)
	if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		// On Windows the program kept from the last upgrade may still be running (it waits there for the program it
		// started, restart_windows.go), and a running program's file cannot be deleted, only renamed: move it aside.
		// Leftovers removes it at a later start.
		os.Rename(old, old+"-"+time.Now().UTC().Format("20060102T150405.000"))
	}
	if err := os.Rename(exe, old); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("the running program cannot be moved aside: %v", err)
	}
	if err := os.Rename(tmp, exe); err != nil {
		os.Rename(old, exe) // (put it back)
		os.Remove(tmp)
		return fmt.Errorf("the new program cannot be put in place: %v", err)
	}
	return os.WriteFile(PreviousVersion(exe), []byte(running+"\n"), 0o644)
}

// Leftovers removes what earlier upgrades could not: kept programs moved aside while they were still running
// (exe.old-<time>) and an unfinished download (exe.new). A file still in use stays for the next time.
func Leftovers(exe string) {
	m, _ := filepath.Glob(exe + ".old-*")
	for _, f := range append(m, exe+".new") {
		os.Remove(f)
	}
}

// Rollback puts the kept program back in place of exe; the one that was in place is kept in its stead (so the upgrade can
// be made again the same way). current is the version running now.
func Rollback(exe, current string) (string, error) {
	old := Previous(exe)
	vb, _ := os.ReadFile(PreviousVersion(exe))
	back := strings.TrimSpace(string(vb))
	if _, err := os.Stat(old); err != nil {
		return "", errors.New("there is no previous version to go back to")
	}
	tmp := exe + ".swap"
	os.Remove(tmp)
	if err := os.Rename(exe, tmp); err != nil {
		return "", err
	}
	if err := os.Rename(old, exe); err != nil {
		os.Rename(tmp, exe)
		return "", err
	}
	if err := os.Rename(tmp, old); err != nil {
		return back, err
	}
	return back, os.WriteFile(PreviousVersion(exe), []byte(current+"\n"), 0o644)
}
