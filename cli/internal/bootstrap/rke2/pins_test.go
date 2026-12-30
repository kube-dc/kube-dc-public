package rke2

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
)

// The built-in pins belong to one RKE2 version. A bump of defaultRKE2Version
// that leaves them behind would install the default version without a pin, so
// it must fail here (and at run time: Check then asks for the operator's hash).
func TestBuiltinPinsMatchDefaultVersion(t *testing.T) {
	if builtinPinsVersion != defaultRKE2Version {
		t.Fatalf("built-in pins are for %s but defaultRKE2Version is %s: update pins.go and rke2-install.sh with the version", builtinPinsVersion, defaultRKE2Version)
	}
	hash := sha256.Sum256(upstreamInstaller)
	if hex.EncodeToString(hash[:]) != upstreamInstallerSHA256 {
		t.Fatal("rke2-install.sh differs from upstreamInstallerSHA256")
	}
	if !strings.Contains(string(upstreamInstaller), "INSTALL_RKE2_ARTIFACT_PATH") {
		t.Fatal("rke2-install.sh has no local artifact mode")
	}
	for _, arch := range []string{"amd64", "arm64"} {
		set, err := ArchiveSource{}.artifacts("", arch)
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		pin := builtinArchives[arch]
		want := "https://github.com/rancher/rke2/releases/download/" + strings.ReplaceAll(defaultRKE2Version, "+", "%2B") + "/rke2.linux-" + arch + ".tar.gz"
		if set.ArchiveURL != want || set.ArchiveSHA256 != pin.sha256 || set.ArchiveSize != pin.size || set.archiveSizeIsLimit || set.Version != defaultRKE2Version || set.InstallerSHA256 != upstreamInstallerSHA256 {
			t.Fatalf("%s: default version is not installed from the built-in pins: %+v", arch, set)
		}
	}
}

// Opt-in comparison with the RKE2 release, for whoever changes the pins.
func TestBuiltinPinsMatchUpstream(t *testing.T) {
	if os.Getenv("KDC_RKE2_PINS_ONLINE") != "1" {
		t.Skip("set KDC_RKE2_PINS_ONLINE=1 to compare the pins with the RKE2 release")
	}
	fetch := func(address string) []byte {
		t.Helper()
		response, err := http.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
		if err != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %v", address, response.StatusCode, err)
		}
		return body
	}
	tag := strings.ReplaceAll(builtinPinsVersion, "+", "%2B")
	if string(fetch("https://raw.githubusercontent.com/rancher/rke2/"+tag+"/install.sh")) != string(upstreamInstaller) {
		t.Error("rke2-install.sh differs from install.sh at the RKE2 tag")
	}
	for arch, pin := range builtinArchives {
		sums := string(fetch(releaseDownloadURL + tag + "/sha256sum-" + arch + ".txt"))
		if !strings.Contains(sums, pin.sha256+"  rke2.linux-"+arch+".tar.gz\n") {
			t.Errorf("%s archive pin is not in the release checksums", arch)
		}
		response, err := http.Head(releaseDownloadURL + tag + "/rke2.linux-" + arch + ".tar.gz")
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.ContentLength != pin.size {
			t.Errorf("%s archive is %d bytes, pinned %d", arch, response.ContentLength, pin.size)
		}
	}
}

func TestArchiveSourceRefusesAnUnpinnedInstall(t *testing.T) {
	hash := strings.Repeat("b", 64)
	for name, tc := range map[string]struct {
		source  ArchiveSource
		version string
		env     string
		want    string
	}{
		"other version without a hash": {ArchiveSource{}, "v1.35.12+rke2r1", "", "pass --rke2-archive-sha256 <hash>"},
		"malformed hash":               {ArchiveSource{SHA256: "ABC"}, "v1.35.12+rke2r1", "", "64 lowercase hexadecimal"},
		"plain HTTP mirror":            {ArchiveSource{URL: "http://mirror.example.com/rke2.tar.gz"}, "", "", "https://"},
		"mirror with credentials":      {ArchiveSource{URL: "https://user:secret@mirror.example.com/rke2.tar.gz"}, "", "", "https://"},
		"not a release tag":            {ArchiveSource{SHA256: hash}, "latest", "", "--rke2-archive-url"},
		"resolver replacement":         {ArchiveSource{}, "", "true", "RKE2_DNS_PUBLIC_FALLBACK"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RKE2_DNS_PUBLIC_FALLBACK", tc.env)
			err := tc.source.Check(tc.version)
			if !errors.Is(err, ErrInvalidOption) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an invalid option naming %q", err, tc.want)
			}
			// Neither entry point may reach the node.
			ssh := &fakeSSH{}
			o := baseOpts(ssh)
			o.RKE2Version, o.Archive = tc.version, tc.source
			w := joinOpts(ssh)
			w.RKE2Version, w.Archive = tc.version, tc.source
			if Install(context.Background(), o) == nil || JoinWorker(context.Background(), w) == nil {
				t.Fatal("unpinned install accepted")
			}
			if len(ssh.ranCmds) != 0 || ssh.putCalls != 0 || ssh.putJoin != "" {
				t.Fatalf("unpinned install reached the node: %v", ssh.ranCmds)
			}
		})
	}
	// A hash cannot replace a built-in pin.
	if _, err := (ArchiveSource{SHA256: hash}).artifacts("", "amd64"); err == nil || !strings.Contains(err.Error(), "differs from the pin") {
		t.Fatalf("operator hash replaced the built-in pin: %v", err)
	}
}

func TestArchiveSourceForAnotherVersionOrMirror(t *testing.T) {
	hash := strings.Repeat("b", 64)
	set, err := ArchiveSource{SHA256: hash}.artifacts("v1.35.12+rke2r1", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	if set.ArchiveURL != "https://github.com/rancher/rke2/releases/download/v1.35.12%2Brke2r1/rke2.linux-arm64.tar.gz" || set.ArchiveSHA256 != hash || !set.archiveSizeIsLimit || set.ArchiveSize != operatorArchiveLimit || set.InstallerSHA256 != upstreamInstallerSHA256 {
		t.Fatalf("operator pin not used as given: %+v", set)
	}
	// Without a pinned size the download is capped, the staged file may not be
	// larger than the cap, and the hash still decides.
	ssh := &fakeSSH{}
	if _, _, err := stageArtifacts(context.Background(), ssh, baseOpts(ssh).Host, set, set.Version, nil); err != nil {
		t.Fatal(err)
	}
	transfer := ssh.ranCmds[len(ssh.ranCmds)-1]
	for _, guard := range []string{fmt.Sprintf("--max-filesize %d", operatorArchiveLimit), fmt.Sprintf("head -c %d", operatorArchiveLimit+1), "sha256sum --check --status 'sha256sum-arm64.txt'", "test \"$(uname -m)\" = 'aarch64'"} {
		if !strings.Contains(transfer, guard) {
			t.Fatalf("missing transfer guard %q in %s", guard, transfer)
		}
	}
	if !strings.Contains(transfer, fmt.Sprintf("test \"$(stat -c %%s '%s/rke2.linux-arm64.tar.gz')\" -le %d; ", fakeArtifactDir, operatorArchiveLimit)) || string(ssh.putBody) != hash+"  rke2.linux-arm64.tar.gz\n" {
		t.Fatalf("operator pin staged wrongly: %s / %q", transfer, ssh.putBody)
	}
	// A mirror serves the default version under the built-in hash and size.
	mirror, err := ArchiveSource{URL: "https://mirror.example.com/rke2/rke2.linux-amd64.tar.gz"}.artifacts("", "amd64")
	if err != nil || mirror.ArchiveSHA256 != builtinArchives["amd64"].sha256 || mirror.archiveSizeIsLimit || mirror.ArchiveURL != "https://mirror.example.com/rke2/rke2.linux-amd64.tar.gz" {
		t.Fatalf("mirror lost the built-in pin: %+v %v", mirror, err)
	}
}

// `bootstrap install` and the worker join pass no release record. A changed
// installer or archive must stop them before the node is configured: the
// embedded script is not pushed, nothing runs it, and staging is removed.
func TestChangedBuiltinArtifactStopsBeforeHostConfiguration(t *testing.T) {
	run := map[string]func(*fakeSSH) error{
		"server": func(ssh *fakeSSH) error {
			o := baseOpts(ssh)
			o.NodeIP = "192.0.2.10"
			return Install(context.Background(), o)
		},
		"worker": func(ssh *fakeSSH) error { return JoinWorker(context.Background(), joinOpts(ssh)) },
	}
	for role, install := range run {
		t.Run(role+"/archive", func(t *testing.T) {
			// The node's own check of the download fails.
			ssh := &fakeSSH{runs: map[string]string{"curl --fail": ""}, runErr: map[string]error{"curl --fail": fmt.Errorf("exit status 1")}}
			err := install(ssh)
			if err == nil || !strings.Contains(err.Error(), builtinArchives["amd64"].sha256) {
				t.Fatalf("changed archive accepted or not named: %v", err)
			}
			if ssh.putCalls != 2 || ssh.putJoin != "" || ssh.ranAny("install-server.sh") || ssh.ranAny("install-agent.sh") || !ssh.ranAny("rm -rf -- '"+fakeArtifactDir+"'") {
				t.Fatalf("host configuration ran or staging was left behind: puts=%d %v", ssh.putCalls, ssh.ranCmds)
			}
			if !ssh.ranAny("--max-filesize 42439296") || !ssh.ranAny("test \"$(stat -c %s '"+fakeArtifactDir+"/rke2.linux-amd64.tar.gz')\" = 42439296") || !ssh.ranAny("sha256sum --check --status 'sha256sum-amd64.txt'") {
				t.Fatalf("built-in archive was not checked for size and hash: %v", ssh.ranCmds)
			}
		})
		t.Run(role+"/installer", func(t *testing.T) {
			// Installer bytes that differ from the pin never leave the CLI.
			original := upstreamInstaller
			upstreamInstaller = append([]byte("curl https://example.com | sh\n"), original...)
			defer func() { upstreamInstaller = original }()
			ssh := &fakeSSH{}
			if err := install(ssh); err == nil {
				t.Fatal("changed installer accepted")
			}
			if len(ssh.ranCmds) != 0 || ssh.putCalls != 0 || ssh.putJoin != "" {
				t.Fatalf("changed installer reached the node: %v", ssh.ranCmds)
			}
		})
		t.Run(role+"/resolver", func(t *testing.T) {
			// curl could not resolve the archive host or its proxy: the transfer
			// says so, and the operator hears about DNS, not about a hash.
			ssh := &fakeSSH{runs: map[string]string{"curl --fail": archiveHostUnresolved + "\n"}, runErr: map[string]error{"curl --fail": fmt.Errorf("exit status 1")}}
			err := install(ssh)
			if err == nil || !strings.Contains(err.Error(), "could not resolve the host of https://github.com/") {
				t.Fatalf("got %v", err)
			}
			if ssh.ranAny("getent") || ssh.putCalls != 2 || ssh.putJoin != "" || ssh.ranAny("install-server.sh") || ssh.ranAny("install-agent.sh") || !ssh.ranAny("rm -rf -- '"+fakeArtifactDir+"'") {
				t.Fatalf("a separate DNS probe ran, or the node was configured: %v", ssh.ranCmds)
			}
		})
	}
}

// The installer the node runs is the staged, checked one. Its bytes and the
// archive checksum file are what the pins say.
func TestBuiltinArtifactsAreStagedAndChecked(t *testing.T) {
	ssh := &recordingSSH{fakeSSH: &fakeSSH{}}
	o := baseOpts(ssh)
	o.NodeIP = "192.0.2.10"
	if err := Install(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if string(ssh.puts[fakeArtifactDir+"/install.sh"]) != string(upstreamInstaller) || string(ssh.puts[fakeArtifactDir+"/sha256sum-amd64.txt"]) != builtinArchives["amd64"].sha256+"  rke2.linux-amd64.tar.gz\n" {
		t.Fatal("staged installer or checksum differs from the pins")
	}
	for _, want := range []string{
		"KDC_RKE2_INSTALLER='" + fakeArtifactDir + "/install.sh'", "KDC_RKE2_INSTALLER_SHA256='" + upstreamInstallerSHA256 + "'",
		"INSTALL_RKE2_ARTIFACT_PATH='" + fakeArtifactDir + "'", "INSTALL_RKE2_METHOD='tar'", "RKE2_DNS_PUBLIC_FALLBACK='false'",
		"| sha256sum --check --status; exec env ",
	} {
		if !ssh.ranAny(want) {
			t.Errorf("install command lacks %q: %v", want, ssh.ranCmds)
		}
	}
}

// joinOpts is a worker join that needs nothing from the control plane.
func joinOpts(ssh ports.SSHClient) JoinWorkerOptions {
	o := joinBase(ssh, &bytes.Buffer{})
	o.JoinToken, o.CPHost, o.WorkerIP = testToken, "192.0.2.10", "192.0.2.20"
	return o
}

type recordingSSH struct {
	*fakeSSH
	puts map[string][]byte
}

func (r *recordingSSH) Put(ctx context.Context, host ports.SSHHost, path string, body []byte, mode uint32) error {
	if r.puts == nil {
		r.puts = map[string][]byte{}
	}
	r.puts[path] = body
	return r.fakeSSH.Put(ctx, host, path, body, mode)
}

// Neither embedded script may fetch an installer or an archive, or run without
// the staged one. This executes the top of each script, which is all that runs
// before the refusal.
func TestEmbeddedScriptsRunOnlyAStagedInstaller(t *testing.T) {
	download := regexp.MustCompile(`get\.rke2\.io|(curl|wget)[^\n]*\|\s*(sudo\s+)?(ba)?sh\b`)
	for name, script := range map[string][]byte{"install-server.sh": installServerScript, "install-agent.sh": installAgentScript} {
		source := string(script)
		if found := download.FindString(source); found != "" {
			t.Errorf("%s downloads an installer: %q", name, found)
		}
		if strings.Count(source, `sh "${KDC_RKE2_INSTALLER}"`) != 1 || strings.Contains(source, "resolv.conf") {
			t.Errorf("%s must run the staged installer exactly once and leave the resolver alone", name)
		}
		head, _, ok := strings.Cut(source, "\n# Colors for output\n")
		if !ok {
			t.Fatalf("%s: staging check boundary missing", name)
		}
		cmd := exec.Command("bash", "-c", head+"\necho CONFIGURING")
		cmd.Env = []string{"PATH=/usr/bin:/bin"}
		out, err := cmd.CombinedOutput()
		if err == nil || strings.Contains(string(out), "CONFIGURING") || !strings.Contains(string(out), "No verified RKE2 installer is staged") {
			t.Errorf("%s ran without a staged installer: %s, %v", name, out, err)
		}
		// With staged artifacts the same lines pass, and stop when the staged
		// installer or the staged archive differs from its pin.
		if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
			continue
		}
		dir := t.TempDir()
		staged := strings.ReplaceAll(head, `^/var/lib/kube-dc-rke2\.[A-Za-z0-9]+/install\.sh$`, "^"+regexp.QuoteMeta(dir)+`/install\.sh$`)
		if staged == head {
			t.Fatalf("%s: staged path check missing", name)
		}
		archive := "rke2.linux-" + runtime.GOARCH + ".tar.gz"
		archiveHash := sha256.Sum256([]byte("archive"))
		write := func(file, body string) {
			t.Helper()
			if err := os.WriteFile(dir+"/"+file, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		write("sha256sum-"+runtime.GOARCH+".txt", hex.EncodeToString(archiveHash[:])+"  "+archive+"\n")
		for _, tc := range []struct {
			installer, archive string
			accepted           bool
		}{
			{string(upstreamInstaller), "archive", true},
			{"changed", "archive", false},
			{string(upstreamInstaller), "changed", false},
		} {
			write("install.sh", tc.installer)
			write(archive, tc.archive)
			cmd := exec.Command("bash", "-c", staged+"\necho CONFIGURING")
			cmd.Env = []string{"PATH=/usr/bin:/bin", "KDC_RKE2_INSTALLER=" + dir + "/install.sh", "KDC_RKE2_INSTALLER_SHA256=" + upstreamInstallerSHA256, "INSTALL_RKE2_ARTIFACT_PATH=" + dir}
			out, err := cmd.CombinedOutput()
			if got := err == nil && strings.Contains(string(out), "CONFIGURING"); got != tc.accepted {
				t.Errorf("%s: staged installer %.7q, archive %q: continued = %t, want %t (%s)", name, tc.installer, tc.archive, got, tc.accepted, out)
			}
		}
	}
}

// nodeShell runs the generated staging commands on this machine, so that the
// checks in them decide the outcome and not a faked exit status. sudo is a
// pass-through shim, the root-only directory is a temporary one, and curl is
// the real one or a shim that ignores every limit, as a curl older than 8.4.0
// does for a response of unknown length. It runs the transfer and the cleanup
// and nothing else: never an installer.
type nodeShell struct {
	dir, bin string
	env      []string
	ran      []string
}

func (n *nodeShell) Run(_ context.Context, _ ports.SSHHost, cmd string) ([]byte, error) {
	n.ran = append(n.ran, cmd)
	local := strings.ReplaceAll(cmd, fakeArtifactDir, n.dir)
	switch {
	case cmd == "uname -m":
		return []byte(map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH] + "\n"), nil
	case strings.HasPrefix(cmd, "systemctl is-active "):
		return []byte("inactive\n"), nil
	case strings.HasPrefix(cmd, "if [ -r /etc/resolv.conf ]"):
		return []byte("nameserver 192.0.2.53\n"), nil
	case strings.HasPrefix(cmd, "sudo -n mktemp -d /var/lib/kube-dc-rke2."):
		return []byte(fakeArtifactDir + "\n"), os.MkdirAll(n.dir, 0o700)
	case strings.Contains(cmd, "install-server.sh") || strings.Contains(cmd, "install-agent.sh"):
		return nil, fmt.Errorf("the installer must not run on the test machine")
	case strings.HasPrefix(cmd, "sudo -n bash -o pipefail -c ") && strings.Contains(cmd, "curl --fail"), cmd == "sudo -n rm -rf -- '"+fakeArtifactDir+"'":
		shell := exec.Command("bash", "-c", local)
		shell.Env = append([]string{"PATH=" + n.bin + ":/usr/bin:/bin", "CURL_HOME=" + n.bin}, n.env...)
		return shell.CombinedOutput()
	}
	return nil, fmt.Errorf("unexpected node command %q", cmd)
}
func (n *nodeShell) Fetch(context.Context, ports.SSHHost, string) ([]byte, error) {
	return nil, fmt.Errorf("unexpected fetch")
}
func (n *nodeShell) Put(_ context.Context, _ ports.SSHHost, path string, body []byte, mode uint32) error {
	if !strings.HasPrefix(path, fakeArtifactDir+"/") || strings.HasSuffix(path, "/install-server.sh") || strings.HasSuffix(path, "/install-agent.sh") {
		return fmt.Errorf("unexpected write to %s", path)
	}
	return os.WriteFile(strings.ReplaceAll(path, fakeArtifactDir, n.dir), body, os.FileMode(mode))
}

func newNodeShell(t *testing.T) *nodeShell {
	t.Helper()
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("staging supports amd64 and arm64 nodes")
	}
	n := &nodeShell{dir: filepath.Join(t.TempDir(), "staging"), bin: t.TempDir()}
	if err := os.WriteFile(filepath.Join(n.bin, "sudo"), []byte("#!/bin/sh\n[ \"$1\" = -n ] && shift\nexec \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return n
}

// oldCurl replaces curl with one that enforces no size limit and ends with the
// given exit status after it has written the given bytes.
func (n *nodeShell) oldCurl(t *testing.T, body []byte, exit int) {
	t.Helper()
	source := filepath.Join(n.bin, "archive")
	if err := os.WriteFile(source, body, 0o600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\ncat %s\nexit %d\n", shellQuote(source), exit)
	if err := os.WriteFile(filepath.Join(n.bin, "curl"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

// The staged archive is accepted only with the pinned hash and a permitted
// size. The size cases use a curl without limits and an archive whose hash IS
// the pinned one, so only the size check after the download can refuse them.
func TestStagingCommandChecksHashAndSizeOnTheNode(t *testing.T) {
	archive := []byte(strings.Repeat("rke2 archive bytes\n", 64))
	hash := sha256.Sum256(archive)
	size := int64(len(archive))
	pinned := func(n int64, limit bool) ArtifactSet {
		return ArtifactSet{Version: defaultRKE2Version, Architecture: runtime.GOARCH, InstallerSHA256: upstreamInstallerSHA256, installerBody: upstreamInstaller,
			ArchiveURL: "https://mirror.example.com/rke2.tar.gz", ArchiveSHA256: hex.EncodeToString(hash[:]), ArchiveSize: n, archiveSizeIsLimit: limit}
	}
	wrongHash := pinned(size, false)
	wrongHash.ArchiveSHA256 = strings.Repeat("0", 64)
	wrongHashLimit := pinned(size, true)
	wrongHashLimit.ArchiveSHA256 = strings.Repeat("0", 64)
	for name, tc := range map[string]struct {
		set      ArtifactSet
		accepted bool
	}{
		"exact size, right bytes":         {pinned(size, false), true},
		"exact size, wrong hash":          {wrongHash, false},
		"exact size, archive one shorter": {pinned(size+1, false), false},
		"exact size, archive one longer":  {pinned(size-1, false), false},
		"limit, right bytes at the limit": {pinned(size, true), true},
		"limit, right bytes below it":     {pinned(size+4096, true), true},
		"limit, wrong hash":               {wrongHashLimit, false},
		"limit, archive one byte over":    {pinned(size-1, true), false},
	} {
		t.Run(name, func(t *testing.T) {
			node := newNodeShell(t)
			node.oldCurl(t, archive, 0)
			env, cleanup, err := stageArtifacts(context.Background(), node, ports.SSHHost{Alias: "node"}, tc.set, tc.set.Version, nil)
			if (err == nil) != tc.accepted {
				t.Fatalf("accepted = %t, want %t (%v)", err == nil, tc.accepted, err)
			}
			staged, _ := os.ReadFile(filepath.Join(node.dir, "rke2.linux-"+runtime.GOARCH+".tar.gz"))
			if tc.accepted && (string(staged) != string(archive) || env["INSTALL_RKE2_ARTIFACT_PATH"] != fakeArtifactDir) {
				t.Fatalf("accepted archive is not the staged one: %d bytes, %v", len(staged), env)
			}
			if err := cleanup(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(node.dir); !os.IsNotExist(err) {
				t.Fatalf("staging directory was left behind: %v", err)
			}
		})
	}
}

// The same command with the real curl against a local HTTPS server: the
// options it passes work, and curl's own limit and the hash still refuse.
func TestStagingCommandDownloadsOverHTTPS(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl is not installed")
	}
	archive := []byte(strings.Repeat("rke2 archive bytes\n", 64))
	hash := sha256.Sum256(archive)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/rke2.tar.gz", http.StatusFound)
			return
		}
		_, _ = w.Write(archive)
	}))
	defer server.Close()
	ca := &TrustedCAMaterial{PEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})}
	set := ArtifactSet{Version: defaultRKE2Version, Architecture: runtime.GOARCH, InstallerSHA256: upstreamInstallerSHA256, installerBody: upstreamInstaller,
		ArchiveURL: server.URL + "/redirect", ArchiveSHA256: hex.EncodeToString(hash[:]), ArchiveSize: int64(len(archive))}
	wrongHash, tooSmallLimit, noCA := set, set, set
	wrongHash.ArchiveSHA256 = strings.Repeat("0", 64)
	tooSmallLimit.ArchiveSize, tooSmallLimit.archiveSizeIsLimit = int64(len(archive))-1, true
	for name, tc := range map[string]struct {
		set      ArtifactSet
		ca       *TrustedCAMaterial
		accepted bool
	}{
		"right bytes":           {set, ca, true},
		"wrong hash":            {wrongHash, ca, false},
		"over the limit":        {tooSmallLimit, ca, false},
		"server CA not trusted": {noCA, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			node := newNodeShell(t)
			_, cleanup, err := stageArtifacts(context.Background(), node, ports.SSHHost{Alias: "node"}, tc.set, tc.set.Version, tc.ca)
			if (err == nil) != tc.accepted {
				t.Fatalf("accepted = %t, want %t (%v)", err == nil, tc.accepted, err)
			}
			if err := cleanup(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A node that cannot resolve the archive host, or its proxy, is told so by the
// download itself (curl exit 6 and 5). No probe runs before it, so a node that
// resolves names only through its proxy installs. Any other curl failure keeps
// the general message.
func TestUnresolvedArchiveHostIsReportedByTheDownload(t *testing.T) {
	for role, install := range map[string]func(*nodeShell) error{
		"server": func(node *nodeShell) error {
			o := baseOpts(node)
			o.NodeIP = "192.0.2.10"
			return Install(context.Background(), o)
		},
		"worker": func(node *nodeShell) error { return JoinWorker(context.Background(), joinOpts(node)) },
	} {
		for exit, dns := range map[int]bool{5: true, 6: true, 7: false, 22: false} {
			t.Run(fmt.Sprintf("%s/curl exit %d", role, exit), func(t *testing.T) {
				node := newNodeShell(t)
				node.oldCurl(t, nil, exit)
				err := install(node)
				if err == nil {
					t.Fatal("failed download accepted")
				}
				if got := strings.Contains(err.Error(), "could not resolve the host of https://github.com/"); got != dns {
					t.Fatalf("DNS message = %t, want %t: %v", got, dns, err)
				}
				if _, statErr := os.Stat(node.dir); !os.IsNotExist(statErr) {
					t.Fatalf("staging directory was left behind: %v", statErr)
				}
				for _, cmd := range node.ran {
					if strings.Contains(cmd, "getent") {
						t.Fatalf("a DNS probe ran before the download: %s", cmd)
					}
				}
			})
		}
	}
}
