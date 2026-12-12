// Command navtexsign makes the project's release-signing key and signs a release's SHA256SUMS file, so that navtexd can
// check a package before it installs it (internal/update).
//
//	navtexsign keygen -out FILE     make a key pair: the private key goes to FILE (keep it safe, never in the repository),
//	                                the public key is printed (it goes into internal/update/key.go)
//	navtexsign sign -key FILE SUMS  write SUMS.sig, the signature of the sums file SUMS
//	navtexsign verify -pub KEY SUMS check SUMS.sig against SUMS with a public key (default: the one built into navtexd),
//	                                 and each package SUMS lists that is in the same folder against its checksum
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"navtex/internal/update"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	out := fs.String("out", "", "keygen: file for the private key")
	keyFile := fs.String("key", "", "sign: the private key file")
	pubText := fs.String("pub", "", "verify: the public key (base64); default: the key built into navtexd")
	fs.Parse(os.Args[2:])
	switch os.Args[1] {
	case "keygen":
		if *out == "" {
			die("keygen needs -out FILE")
		}
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		check(err)
		f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // (never overwrites a key)
		check(err)
		_, err = f.WriteString(base64.StdEncoding.EncodeToString(priv.Seed()) + "\n")
		check(err)
		check(f.Close())
		fmt.Printf("Private key written to %s. Keep it safe and out of the repository: whoever has it can sign releases.\n", *out)
		fmt.Printf("Public key (send this one, it goes into internal/update/key.go):\n%s\n", base64.StdEncoding.EncodeToString(pub))
	case "sign":
		if *keyFile == "" || fs.NArg() != 1 {
			die("sign needs -key FILE and the sums file")
		}
		kb, err := os.ReadFile(*keyFile)
		check(err)
		key, err := update.ParsePrivateKey(string(kb))
		check(err)
		data, err := os.ReadFile(fs.Arg(0))
		check(err)
		sig := update.Sign(key, data)
		check(os.WriteFile(fs.Arg(0)+".sig", []byte(sig), 0o644))
		check(update.Verify(key.Public().(ed25519.PublicKey), data, sig))
		fmt.Printf("Signed: %s.sig (publish it with the release, next to %s)\n", fs.Arg(0), fs.Arg(0))
	case "verify":
		if fs.NArg() != 1 {
			die("verify needs the sums file")
		}
		text := *pubText
		if text == "" {
			text = update.PublicKey
		}
		pub, err := update.ParsePublicKey(text)
		check(err)
		data, err := os.ReadFile(fs.Arg(0))
		check(err)
		sig, err := os.ReadFile(fs.Arg(0) + ".sig")
		check(err)
		check(update.Verify(pub, data, string(sig)))
		fmt.Println("The signature is good.")
		// the packages it lists that are in the same folder
		bad := false
		for _, line := range strings.Split(string(data), "\n") {
			f := strings.Fields(line)
			if len(f) != 2 {
				continue
			}
			name := strings.TrimPrefix(f[1], "*")
			b, err := os.ReadFile(filepath.Join(filepath.Dir(fs.Arg(0)), name))
			if err != nil {
				fmt.Printf("  %s: not here\n", name)
				continue
			}
			h := sha256.Sum256(b)
			if hex.EncodeToString(h[:]) == strings.ToLower(f[0]) {
				fmt.Printf("  %s: matches\n", name)
			} else {
				fmt.Printf("  %s: DOES NOT MATCH\n", name)
				bad = true
			}
		}
		if bad {
			os.Exit(1)
		}
	default:
		usage()
	}
}

func usage() {
	die("usage: navtexsign keygen -out FILE | sign -key FILE SUMS | verify [-pub KEY] SUMS")
}

func check(err error) {
	if err != nil {
		die(err.Error())
	}
}

func die(s string) {
	fmt.Fprintln(os.Stderr, s)
	os.Exit(1)
}
