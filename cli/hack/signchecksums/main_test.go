package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/selfupdate"
)

func newKey(t *testing.T) (private, public string) {
	t.Helper()
	var out, err bytes.Buffer
	if e := run([]string{"-keygen"}, "", "", &out, &err); e != nil {
		t.Fatal(e)
	}
	return strings.TrimSpace(out.String()), strings.TrimSpace(err.String())
}

func TestASignedListIsAcceptedForItsTagOnly(t *testing.T) {
	private, public := newKey(t)
	dir := t.TempDir()
	list, signature := filepath.Join(dir, "checksums.txt"), filepath.Join(dir, "checksums.txt.sig")
	sum := strings.Repeat("ab", 32)
	if err := os.WriteFile(list, []byte(sum+"  kube-dc_linux_amd64\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"v1.2.3", list, signature}, private+"\n", public, nil, nil); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(list)
	sig, _ := os.ReadFile(signature)
	raw, _ := base64.StdEncoding.DecodeString(public)
	if got, err := selfupdate.Verified("v1.2.3", data, sig, ed25519.PublicKey(raw), "kube-dc_linux_amd64"); err != nil || got != sum {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := selfupdate.Verified("v1.2.4", data, sig, ed25519.PublicKey(raw), "kube-dc_linux_amd64"); err == nil {
		t.Fatal("accepted under another tag")
	}
}

func TestNothingIsSignedWithAKeyTheCLIDoesNotHave(t *testing.T) {
	private, public := newKey(t)
	_, other := newKey(t)
	dir := t.TempDir()
	list, signature := filepath.Join(dir, "checksums.txt"), filepath.Join(dir, "checksums.txt.sig")
	if err := os.WriteFile(list, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		tag, key, builtIn, want string
	}{
		"another key":       {"v1.2.3", private, other, "would refuse the release"},
		"no key in the CLI": {"v1.2.3", private, "", "would refuse the release"},
		"no signing key":    {"v1.2.3", "", public, "must be the base64"},
		"not a release tag": {"main", private, public, "not a release tag"},
		"a tag and a line":  {"v1.2.3\n", private, public, "not a release tag"},
	} {
		err := run([]string{c.tag, list, signature}, c.key, c.builtIn, nil, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && private != "" && strings.Contains(err.Error(), private) {
			t.Errorf("%s: the private key is in the message", name)
		}
	}
	if _, err := os.Stat(signature); !os.IsNotExist(err) {
		t.Fatal("a signature was written")
	}
}
