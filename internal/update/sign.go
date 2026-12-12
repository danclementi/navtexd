package update

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
)

// A release is signed by signing its SHA256SUMS file with the project's ed25519 key (cmd/navtexsign); the signature is
// published next to it as SHA256SUMS-vX.txt.sig, one line of base64. The program carries the public key (PublicKey) and
// installs a package only when the signature of the sums file checks and the package's SHA-256 is the one listed in it.

// ParsePublicKey reads a public key written by navtexsign keygen (base64 of the 32 bytes).
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("not an ed25519 public key")
	}
	return ed25519.PublicKey(b), nil
}

// ParsePrivateKey reads a private key file written by navtexsign keygen (base64 of the 32-byte seed).
func ParsePrivateKey(s string) (ed25519.PrivateKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.SeedSize {
		return nil, errors.New("not an ed25519 private key file")
	}
	return ed25519.NewKeyFromSeed(b), nil
}

// Sign returns the signature line for data.
func Sign(key ed25519.PrivateKey, data []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, data)) + "\n"
}

// Verify checks a signature line against data.
func Verify(pub ed25519.PublicKey, data []byte, sig string) error {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sig))
	if err != nil || len(b) != ed25519.SignatureSize {
		return errors.New("the signature is not readable")
	}
	if !ed25519.Verify(pub, data, b) {
		return errors.New("the signature does not match: the file was changed or not signed with the project's key")
	}
	return nil
}
