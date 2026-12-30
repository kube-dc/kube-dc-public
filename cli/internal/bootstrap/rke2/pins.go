package rke2

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	_ "embed"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
)

// Built-in RKE2 pins.
//
// No install path runs an installer script, or unpacks an RKE2 archive, that
// was not checked against a SHA-256 from one of three places: a release record
// (the guided engine's ArtifactSet, which wins when present), the pins below
// for the default RKE2 version, or the operator's ArchiveSource for another
// version.
//
// upstreamInstaller is install.sh of rancher/rke2 at the tag builtinPinsVersion
// (commit 4a4e41249cbaa3a80cf8cf656cd3f09efec7dda3), byte for byte:
//
//	https://raw.githubusercontent.com/rancher/rke2/v1.36.8%2Brke2r1/install.sh
//
// The CLI pushes these bytes to the node, so the node never downloads an
// installer. With INSTALL_RKE2_ARTIFACT_PATH set the script checks and unpacks
// the staged archive and downloads nothing. It does not read the version, so
// the same bytes install the archive of any RKE2 version.
//
// builtinArchives holds, per architecture, the rke2.linux-<arch>.tar.gz line of
//
//	https://github.com/rancher/rke2/releases/download/v1.36.8%2Brke2r1/sha256sum-<arch>.txt
//
// and the size in bytes of that release asset.
//
// To move to another RKE2 version, change defaultRKE2Version, the default in
// both embedded scripts, builtinPinsVersion, the hashes and sizes below and
// rke2-install.sh together, then compare them with the release:
//
//	KDC_RKE2_PINS_ONLINE=1 go test ./internal/bootstrap/rke2 -run TestBuiltinPinsMatchUpstream
const (
	builtinPinsVersion      = "v1.36.8+rke2r1"
	upstreamInstallerSHA256 = "42983c86d1da64a92061d83afb57630cedd69241989f1b0673f3db6c3d92ee6b"
	releaseDownloadURL      = "https://github.com/rancher/rke2/releases/download/"
	// operatorArchiveLimit bounds the download of an archive whose exact size
	// no pin records. A release archive is about 40 MiB.
	operatorArchiveLimit = 512 << 20
)

//go:embed rke2-install.sh
var upstreamInstaller []byte

var builtinArchives = map[string]struct {
	sha256 string
	size   int64
}{
	"amd64": {"5f457ef0b33c4f4e43b7418538bc4dea9d4aef111961a5adb691ee625feb8132", 42439296},
	"arm64": {"5c1292af9075aedcb19bdc9a58cf20873268b1ffa0c8eca1cb8b55586f325870", 37924890},
}

// DefaultVersion is the RKE2 version installed when the caller names none. It
// is the one version the built-in pins cover.
func DefaultVersion() string { return defaultRKE2Version }

var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9a-z.]+)?\+rke2r[0-9]+$`)

// ArchiveSource is what the operator says about the RKE2 release archive
// (--rke2-archive-sha256, --rke2-archive-url). The zero value installs the
// default RKE2 version from the built-in pins.
type ArchiveSource struct {
	// SHA256 of rke2.linux-<arch>.tar.gz. Required for a version that has no
	// built-in pin. It cannot replace a built-in pin.
	SHA256 string
	// URL is an HTTPS address that serves the same archive, for a node that
	// cannot reach the RKE2 release downloads. Empty means those downloads.
	URL string
}

// Check refuses an install that has no pinned archive. It contacts no host, so
// callers run it before the first SSH command.
func (s ArchiveSource) Check(version string) error {
	if version == "" {
		version = defaultRKE2Version
	}
	hash := sha256.Sum256(upstreamInstaller)
	switch {
	case hex.EncodeToString(hash[:]) != upstreamInstallerSHA256:
		return fmt.Errorf("rke2 install: the RKE2 installer built into this CLI differs from its pin; use a released CLI build")
	case os.Getenv("RKE2_DNS_PUBLIC_FALLBACK") == "true":
		return fmt.Errorf("%w: RKE2_DNS_PUBLIC_FALLBACK=true is no longer supported. The RKE2 installer and archive are verified before the node is changed, so the node's resolver is never replaced. Fix DNS on the node, unset the variable and run the command again", ErrInvalidOption)
	case s.SHA256 != "" && !artifactSHA256.MatchString(s.SHA256):
		return fmt.Errorf("%w: --rke2-archive-sha256 must be 64 lowercase hexadecimal characters", ErrInvalidOption)
	case s.URL != "" && !validArchiveURL(s.URL):
		return fmt.Errorf("%w: --rke2-archive-url must be an https:// address without credentials, query or fragment", ErrInvalidOption)
	case s.SHA256 == "" && version != builtinPinsVersion:
		return fmt.Errorf("%w: this CLI carries verified RKE2 pins for %s only. For RKE2 %s pass --rke2-archive-sha256 <hash>: the SHA-256 of rke2.linux-<arch>.tar.gz (amd64 or arm64, as on the node) from sha256sum-<arch>.txt of that RKE2 release. No host was contacted", ErrInvalidOption, builtinPinsVersion, version)
	case s.URL == "" && !releaseTag.MatchString(version):
		return fmt.Errorf("%w: %q is not an RKE2 release tag such as %s; pass --rke2-archive-url with the HTTPS address of its rke2.linux-<arch>.tar.gz", ErrInvalidOption, version, builtinPinsVersion)
	}
	return nil
}

// artifacts returns the pinned installer and archive for one architecture.
func (s ArchiveSource) artifacts(version, arch string) (ArtifactSet, error) {
	if version == "" {
		version = defaultRKE2Version
	}
	if err := s.Check(version); err != nil {
		return ArtifactSet{}, err
	}
	set := ArtifactSet{
		Version: version, Architecture: arch,
		InstallerSHA256: upstreamInstallerSHA256, installerBody: upstreamInstaller,
		ArchiveURL: s.URL, ArchiveSHA256: s.SHA256, ArchiveSize: operatorArchiveLimit, archiveSizeIsLimit: true,
	}
	if pin, ok := builtinArchives[arch]; ok && version == builtinPinsVersion {
		if s.SHA256 != "" && s.SHA256 != pin.sha256 {
			return ArtifactSet{}, fmt.Errorf("%w: --rke2-archive-sha256 differs from the pin this CLI carries for RKE2 %s on %s (%s); omit the flag", ErrInvalidOption, version, arch, pin.sha256)
		}
		set.ArchiveSHA256, set.ArchiveSize, set.archiveSizeIsLimit = pin.sha256, pin.size, false
	}
	if set.ArchiveSHA256 == "" {
		return ArtifactSet{}, fmt.Errorf("%w: this CLI carries no RKE2 %s pin for %s; pass --rke2-archive-sha256", ErrInvalidOption, version, arch)
	}
	if set.ArchiveURL == "" {
		set.ArchiveURL = releaseDownloadURL + strings.ReplaceAll(version, "+", "%2B") + "/rke2.linux-" + arch + ".tar.gz"
	}
	if _, err := set.installer(version); err != nil {
		return ArtifactSet{}, err
	}
	return set, nil
}

// forHost reads the node's architecture, a read-only probe, and returns its
// pinned artifacts.
func (s ArchiveSource) forHost(ctx context.Context, ssh ports.SSHClient, host ports.SSHHost, version string, out io.Writer) (ArtifactSet, error) {
	machine, err := ssh.Run(ctx, host, "uname -m")
	if err != nil {
		return ArtifactSet{}, fmt.Errorf("rke2 install: read the node architecture: %w", err)
	}
	arch := map[string]string{"x86_64": "amd64", "aarch64": "arm64"}[strings.TrimSpace(string(machine))]
	if arch == "" {
		return ArtifactSet{}, fmt.Errorf("%w: node architecture %q is not supported (x86_64 or aarch64)", ErrInvalidOption, strings.TrimSpace(string(machine)))
	}
	set, err := s.artifacts(version, arch)
	if err != nil {
		return ArtifactSet{}, err
	}
	fmt.Fprintf(out, "[rke2] archive %s (%s), sha256 %s\n", set.ArchiveURL, arch, set.ArchiveSHA256)
	fmt.Fprintf(out, "[rke2] installer built into this CLI, sha256 %s; the node checks both before it is changed\n", set.InstallerSHA256)
	return set, nil
}

// stageError explains a failed staging of pinned artifacts that did not come
// from a release record. The download is the test of the node's DNS: there is
// no separate probe, so a node that resolves names only through its HTTPS proxy
// is not stopped. Staging fails before the node is configured, and its
// directory is removed.
func stageError(err error, set ArtifactSet) error {
	var failure stageFailure
	if errors.As(err, &failure) && failure.unresolved {
		return fmt.Errorf("rke2 install: the node could not resolve the host of %s, or of its HTTPS proxy, to download the RKE2 archive. kube-dc does not change the node's resolver: fix DNS or the proxy setting on the node, or pass --rke2-archive-url for a mirror the node can reach. RKE2 was not installed and the node was not configured", set.ArchiveURL)
	}
	return fmt.Errorf("rke2 install: %w. The node downloads %s over HTTPS (and follows its redirects); the bytes must match sha256 %s. RKE2 was not installed", err, set.ArchiveURL, set.ArchiveSHA256)
}
