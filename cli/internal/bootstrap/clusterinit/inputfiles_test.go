package clusterinit

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sized writes body padded with line breaks to exactly size bytes.
func sized(t *testing.T, name string, body []byte, size int64) string {
	t.Helper()
	if int64(len(body)) > size {
		t.Fatalf("%s: body of %d bytes exceeds %d", name, len(body), size)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, append(body, bytes.Repeat([]byte("\n"), int(size)-len(body))...), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func tooLarge(t *testing.T, what string, err error, limit, path string) {
	t.Helper()
	var e *FileTooLargeError
	if !errors.As(err, &e) {
		t.Fatalf("%s over its limit: %v", what, err)
	}
	if !strings.Contains(err.Error(), limit) || strings.Contains(err.Error(), path) {
		t.Fatalf("%s: the message must name the limit and never the path: %q", what, err)
	}
}

func notTooLarge(t *testing.T, what string, err error) {
	t.Helper()
	var e *FileTooLargeError
	if errors.As(err, &e) {
		t.Fatalf("%s at its limit was refused as too large: %v", what, err)
	}
}

// Review round 3: every input material file is read with a bound, the same
// for init and the engine's draft. A file at its limit is read; one byte
// more is refused, naming the file's role and the limit.
func TestInputMaterialFilesAreReadWithABound(t *testing.T) {
	caPEM, _ := testCAPEM(t, true)
	at := sized(t, "ca.pem", caPEM, MaxTrustedCABundleBytes)
	if m, err := LoadTrustedCABundle(at); err != nil || m == nil {
		t.Fatalf("a valid CA bundle of exactly 4 MiB: %v", err)
	}
	over := sized(t, "ca-over.pem", caPEM, MaxTrustedCABundleBytes+1)
	_, err := LoadTrustedCABundle(over)
	tooLarge(t, "CA bundle", err, "4 MiB", over)

	certAt, certOver := sized(t, "tls.crt", []byte("x"), MaxTLSFileBytes), sized(t, "tls-over.crt", []byte("x"), MaxTLSFileBytes+1)
	keyAt, keyOver := sized(t, "tls.key", []byte("x"), MaxTLSFileBytes), sized(t, "tls-over.key", []byte("x"), MaxTLSFileBytes+1)
	_, err = LoadWildcardTLS(certAt, keyAt, "kdc.example.test")
	notTooLarge(t, "wildcard certificate and key", err)
	_, err = LoadWildcardTLS(certOver, keyAt, "kdc.example.test")
	tooLarge(t, "wildcard certificate", err, "1 MiB", certOver)
	_, err = LoadWildcardTLS(certAt, keyOver, "kdc.example.test")
	tooLarge(t, "wildcard key", err, "1 MiB", keyOver)

	secretAt := sized(t, "secret", []byte("wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"), MaxSolverSecretBytes)
	if _, err := LoadDNS01Route53("Z0123456789ABCDEFGHIJ", "", "AKIAEXAMPLEEXAMPLE12", secretAt, ""); err != nil {
		t.Fatalf("a Route53 secret file of exactly 64 KiB: %v", err)
	}
	secretOver := sized(t, "secret-over", []byte("wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"), MaxSolverSecretBytes+1)
	_, err = LoadDNS01Route53("Z0123456789ABCDEFGHIJ", "", "AKIAEXAMPLEEXAMPLE12", secretOver, "")
	tooLarge(t, "Route53 secret file", err, "64 KiB", secretOver)

	tokenAt := sized(t, "token", []byte("x"), MaxSolverSecretBytes)
	_, err = LoadDNS01Cloudflare(TLSModeACMEDNS01Cloudflare, "kdc.example.test", "example.test", tokenAt, "")
	notTooLarge(t, "Cloudflare token file", err)
	tokenOver := sized(t, "token-over", []byte("x"), MaxSolverSecretBytes+1)
	_, err = LoadDNS01Cloudflare(TLSModeACMEDNS01Cloudflare, "kdc.example.test", "example.test", tokenOver, "")
	tooLarge(t, "Cloudflare token file", err, "64 KiB", tokenOver)

	// BindInputMaterial, init's preflight door, refuses the same way.
	o := &InitOptions{TrustedCABundle: over}
	err = BindInputMaterial(o, func(string) string { return "" }, nil)
	var me *InputMaterialError
	if !errors.As(err, &me) || me.Material != MaterialTrustedCA {
		t.Fatalf("BindInputMaterial: %v", err)
	}
	tooLarge(t, "CA bundle through BindInputMaterial", err, "4 MiB", over)
}
