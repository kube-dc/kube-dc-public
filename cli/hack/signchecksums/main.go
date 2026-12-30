// Command signchecksums signs a release's checksums.txt for the CLI's
// self-update (internal/selfupdate verifies it with selfupdate.PublicKey).
//
//	signchecksums -keygen                       print a new private key on stdout, its public half on stderr
//	signchecksums TAG CHECKSUMS SIGNATURE       sign CHECKSUMS as release TAG with $KUBE_DC_UPDATE_SIGNING_KEY
//
// The key is the base64 of an ed25519 seed (32 bytes). GoReleaser calls the
// second form from the release workflow (cli/.goreleaser.yaml, signs:). It
// refuses a key that is not the one the CLI is built with: every CLI would
// refuse that release.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/selfupdate"
)

const usage = "usage: signchecksums -keygen | signchecksums TAG CHECKSUMS SIGNATURE"

var releaseTag = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

func main() {
	if err := run(os.Args[1:], os.Getenv("KUBE_DC_UPDATE_SIGNING_KEY"), selfupdate.PublicKey, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "signchecksums:", err)
		os.Exit(1)
	}
}

func run(args []string, key, builtIn string, stdout, stderr io.Writer) error {
	if len(args) == 1 && args[0] == "-keygen" {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		// The public half first: a stored private key without it is of no use.
		if _, err := fmt.Fprintln(stderr, base64.StdEncoding.EncodeToString(pub)); err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, base64.StdEncoding.EncodeToString(priv.Seed()))
		return err
	}
	if len(args) != 3 {
		return errors.New(usage)
	}
	tag, checksums, signature := args[0], args[1], args[2]
	if !releaseTag.MatchString(tag) {
		return fmt.Errorf("%q is not a release tag", tag)
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(key))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("KUBE_DC_UPDATE_SIGNING_KEY must be the base64 of a 32-byte ed25519 seed")
	}
	private := ed25519.NewKeyFromSeed(seed)
	if public := base64.StdEncoding.EncodeToString(private.Public().(ed25519.PublicKey)); public != builtIn {
		return fmt.Errorf("KUBE_DC_UPDATE_SIGNING_KEY is the key for %s, but this CLI is built with selfupdate.PublicKey %q and would refuse the release", public, builtIn)
	}
	data, err := os.ReadFile(checksums)
	if err != nil {
		return err
	}
	sig := ed25519.Sign(private, selfupdate.SignedMessage(tag, data))
	return os.WriteFile(signature, []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644)
}
