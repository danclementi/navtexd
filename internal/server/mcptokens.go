package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"navtex/internal/atomicfile"
)

// The access tokens of AI assistants (MCP clients, docs/MCP_DESIGN.md section 5). A token is made on the Assistants page
// of Options and shown once; the file keeps only its SHA-256, its name, its scopes and when it was made and last used.
// Every request to /mcp needs one, also from the local network.

const mcpTokenFile = "navtexd_mcp_tokens.json"

// mcpScopes are the scopes a token can have: read (every read tool), write (changes to records, reports) and stations
// (changes to the station table). write and stations include read.
var mcpScopes = []string{"read", "write", "stations"}

const mcpTokenPrefix = "nxd_"

type mcpToken struct {
	ID       string    `json:"id"`   // short public id (for the list and revoking)
	Name     string    `json:"name"` // shown in the system log and on every change the token makes
	Hash     string    `json:"hash"` // hex SHA-256 of the token
	Scopes   []string  `json:"scopes"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"last_used,omitzero"`
	Expires  time.Time `json:"expires,omitzero"` // zero: never
	Origin   string    `json:"origin"`           // "made here" (later: "OAuth: <client>")
}

// has reports whether the token allows scope (write and stations include read).
func (t *mcpToken) has(scope string) bool {
	return slices.Contains(t.Scopes, scope) || scope == "read" && len(t.Scopes) > 0
}

type mcpTokens struct {
	mu    sync.Mutex
	path  string
	list  []*mcpToken
	saved time.Time // when the file was last written (last-used times are saved at most once a minute)
	err   error     // the file could not be read: nothing is accepted until it can (never start with an empty list by mistake)
}

func openMCPTokens(dir string) *mcpTokens {
	t := &mcpTokens{path: filepath.Join(dir, mcpTokenFile)}
	b, err := os.ReadFile(t.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		t.err = err
	default:
		if err := json.Unmarshal(b, &t.list); err != nil {
			t.err = fmt.Errorf("%s: %w", mcpTokenFile, err)
		}
	}
	return t
}

func (t *mcpTokens) saveLocked() error {
	b, err := json.MarshalIndent(t.list, "", " ")
	if err != nil {
		return err
	}
	t.saved = time.Now()
	return atomicfile.Write(t.path, b, 0o600)
}

func hashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

func randomText(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// cleanTokenName checks a token's name: 1 to 40 printable characters.
func cleanTokenName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" || len([]rune(n)) > 40 {
		return "", errors.New("the name must be 1 to 40 characters")
	}
	for _, r := range n {
		if !unicode.IsPrint(r) {
			return "", errors.New("the name may not hold control characters")
		}
	}
	return n, nil
}

// create makes a token and returns it (the only time it is known in full).
func (t *mcpTokens) create(name string, scopes []string, expires time.Time) (string, mcpToken, error) {
	name, err := cleanTokenName(name)
	if err != nil {
		return "", mcpToken{}, err
	}
	var sc []string
	for _, s := range mcpScopes { // (in a fixed order, each once)
		if slices.Contains(scopes, s) {
			sc = append(sc, s)
		}
	}
	for _, s := range scopes {
		if !slices.Contains(mcpScopes, s) {
			return "", mcpToken{}, fmt.Errorf("unknown scope %q (read, write, stations)", s)
		}
	}
	if len(sc) == 0 {
		return "", mcpToken{}, errors.New("choose at least one scope")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return "", mcpToken{}, t.err
	}
	for _, x := range t.list {
		if strings.EqualFold(x.Name, name) {
			return "", mcpToken{}, fmt.Errorf("there is already a token called %q", x.Name)
		}
	}
	tok := mcpTokenPrefix + randomText(30)
	x := &mcpToken{ID: randomText(5), Name: name, Hash: hashToken(tok), Scopes: sc, Created: time.Now().UTC(), Expires: expires.UTC(), Origin: "made here"}
	if expires.IsZero() {
		x.Expires = time.Time{}
	}
	t.list = append(t.list, x)
	if err := t.saveLocked(); err != nil {
		t.list = t.list[:len(t.list)-1]
		return "", mcpToken{}, err
	}
	return tok, *x, nil
}

func (t *mcpTokens) revoke(id string) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return "", t.err
	}
	for i, x := range t.list {
		if x.ID == id {
			t.list = slices.Delete(t.list, i, i+1)
			if err := t.saveLocked(); err != nil {
				t.list = slices.Insert(t.list, i, x)
				return "", err
			}
			return x.Name, nil
		}
	}
	return "", errors.New("no such token")
}

// all returns the tokens (without their hashes), oldest first.
func (t *mcpTokens) all() []mcpToken {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]mcpToken, len(t.list))
	for i, x := range t.list {
		out[i] = *x
		out[i].Hash = ""
	}
	return out
}

// check finds the token, refuses an expired one, and notes when it was used.
func (t *mcpTokens) check(tok string) (mcpToken, bool) {
	if !strings.HasPrefix(tok, mcpTokenPrefix) {
		return mcpToken{}, false
	}
	h := hashToken(tok)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return mcpToken{}, false
	}
	now := time.Now()
	for _, x := range t.list {
		if x.Hash != h {
			continue
		}
		if !x.Expires.IsZero() && now.After(x.Expires) {
			return mcpToken{}, false
		}
		x.LastUsed = now.UTC()
		if now.Sub(t.saved) > time.Minute {
			t.saveLocked() // (only the last-used times: losing one is harmless)
		}
		return *x, true
	}
	return mcpToken{}, false
}

// ---- the Assistants page of Options (administrators only) ----

func (s *Server) mcpTokenRoutes(mux *http.ServeMux, tunnel bool) {
	mux.HandleFunc("GET /api/mcp/tokens", s.admin(tunnel, s.mcpTokenList))
	mux.HandleFunc("POST /api/mcp/tokens", s.admin(tunnel, s.mcpTokenCreate))
	mux.HandleFunc("DELETE /api/mcp/tokens/{id}", s.admin(tunnel, s.mcpTokenRevoke))
}

func (s *Server) mcpTokenList(w http.ResponseWriter, r *http.Request, id Identity) {
	set := s.run.Config().Server
	writeJSON(w, 200, map[string]any{"tokens": s.mcpTok.all(), "scopes": mcpScopes, "enabled": set.MCPEnabled, "tunnel": set.MCPTunnel, "tunnel_listen": set.TunnelListen != ""})
}

func (s *Server) mcpTokenCreate(w http.ResponseWriter, r *http.Request, id Identity) {
	var b struct {
		Name        string   `json:"name"`
		Scopes      []string `json:"scopes"`
		ExpiresDays int      `json:"expires_days"` // 0: never
	}
	if err := readBody(r, &b); err != nil {
		fail(w, 400, err)
		return
	}
	if b.ExpiresDays < 0 || b.ExpiresDays > 3650 {
		fail(w, 400, errors.New("the expiry must be 0 (never) to 3650 days"))
		return
	}
	var exp time.Time
	if b.ExpiresDays > 0 {
		exp = time.Now().Add(time.Duration(b.ExpiresDays) * 24 * time.Hour)
	}
	tok, x, err := s.mcpTok.create(b.Name, b.Scopes, exp)
	if err != nil {
		fail(w, 400, err)
		return
	}
	s.run.Log("info", fmt.Sprintf("assistant access token %q made (%s)", x.Name, strings.Join(x.Scopes, ", ")))
	writeJSON(w, 200, map[string]any{"token": tok, "info": x})
}

func (s *Server) mcpTokenRevoke(w http.ResponseWriter, r *http.Request, id Identity) {
	name, err := s.mcpTok.revoke(r.PathValue("id"))
	if err != nil {
		fail(w, 404, err)
		return
	}
	s.run.Log("info", fmt.Sprintf("assistant access token %q revoked", name))
	writeJSON(w, 200, map[string]any{"ok": true})
}
