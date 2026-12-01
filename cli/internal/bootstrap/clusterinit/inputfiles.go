package clusterinit

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// The most an input material file may hold. No real input comes near these;
// they keep an absurd file from being read into memory whole.
const (
	MaxTrustedCABundleBytes = 4 << 20  // a private CA bundle
	MaxTLSFileBytes         = 1 << 20  // a wildcard certificate chain, or its key
	MaxSolverSecretBytes    = 64 << 10 // a Route53 secret key or a Cloudflare token file
)

// FileTooLargeError is an input file over its limit. It names the file's
// role and the limit, never the path: an operator may have pasted a secret
// where a path belongs.
type FileTooLargeError struct {
	Role  string
	Limit int64
}

func (e *FileTooLargeError) Error() string {
	return fmt.Sprintf("%s is larger than %s, the most init reads for it", e.Role, byteSize(e.Limit))
}

func byteSize(n int64) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MiB", n>>20)
	case n >= 1<<10 && n%(1<<10) == 0:
		return fmt.Sprintf("%d KiB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// readInputFile reads at most limit bytes of the file at path. A longer file
// is a *FileTooLargeError; any other failure is the os error, as
// os.ReadFile returns it.
func readInputFile(path, role string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, &FileTooLargeError{Role: role, Limit: limit}
	}
	return body, nil
}

func isTooLarge(err error) bool {
	var tooLarge *FileTooLargeError
	return errors.As(err, &tooLarge)
}
