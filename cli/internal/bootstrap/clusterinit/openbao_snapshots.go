package clusterinit

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
)

const snapshotCapability = "# scaffold-capability: openbao-tls-snapshots-v1"
const snapshotRecipientsEnv = "SCAFFOLD_OPENBAO_RECIPIENTS"

var snapshotRecipient = regexp.MustCompile("^age1[023456789acdefghjklmnpqrstuvwxyz]{58}$")

// SnapshotCustody records only operator paths. The review binds the public
// recipients separately, through the exact bytes of cluster-config.env.
type SnapshotCustody struct {
	PrimaryPath  string `json:"primaryPath"`
	RecoveryPath string `json:"recoveryPath"`
}

func (s *SnapshotCustody) WriteInstructions(out io.Writer) {
	if s == nil || out == nil {
		return
	}
	fmt.Fprintf(out, "[scaffold] OpenBao primary snapshot identity saved at %s\n", s.PrimaryPath)
	fmt.Fprintf(out, "[scaffold] OpenBao recovery snapshot identity saved at %s\n", s.RecoveryPath)
	fmt.Fprintln(out, "[scaffold] After installation, move the recovery identity to separate offline storage. Losing both keys makes the backups unreadable.")
}

// Resolve existing links even when the final directories do not exist yet.
// Check both locations before making any directories or generating either key.
func snapshotDirectories(work, destination string) ([2]string, error) {
	var dirs [2]string
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return dirs, fmt.Errorf("OpenBao snapshots require a persistent operator home")
	}
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return dirs, err
	}
	for i, location := range []string{".local/state/kube-dc-release/openbao-snapshots", ".config/kube-dc/offline-recovery"} {
		dir := home
		for _, part := range strings.Split(location, "/") {
			dir, err = resolveLink(filepath.Join(dir, part))
			if err != nil {
				return dirs, err
			}
		}
		dirs[i] = dir
	}
	for _, path := range []string{work, destination} {
		if path == "" {
			continue
		}
		root, err := filepath.EvalSymlinks(fromAnywhere(path))
		if err != nil {
			return dirs, err
		}
		for _, dir := range dirs {
			if rel, err := filepath.Rel(root, dir); err == nil && !escapes(rel) {
				return dirs, fmt.Errorf("refusing to create OpenBao snapshot keys inside Fleet or the preparation directory")
			}
		}
	}
	return dirs, nil
}

func snapshotPublicKey(ctx context.Context, key string) (string, error) {
	public, err := exec.CommandContext(ctx, "age-keygen", "-y", key).Output()
	recipient := strings.TrimSpace(string(public))
	if err != nil || !snapshotRecipient.MatchString(recipient) {
		return "", fmt.Errorf("age-keygen did not return a supported OpenBao snapshot recipient")
	}
	return recipient, nil
}

// A fresh attempt gets new files and never overwrites a backup key.
func snapshotRecipients(ctx context.Context, opts ScaffoldOptions, out io.Writer) (string, error) {
	dirs, err := snapshotDirectories(opts.FleetRepo, opts.FleetDestination)
	if err != nil {
		return "", err
	}
	var paths, recipients [2]string
	for i, dir := range dirs {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
		if resolved, err := filepath.EvalSymlinks(dir); err != nil || resolved != dir {
			return "", fmt.Errorf("OpenBao snapshot directory changed during preparation")
		}
		private, err := os.MkdirTemp(dir, strings.ReplaceAll(opts.Plan.ClusterName, "/", "-")+"-")
		if err != nil {
			return "", err
		}
		key := filepath.Join(private, "snapshot.agekey")
		if err := exec.CommandContext(ctx, "age-keygen", "-o", key).Run(); err != nil {
			return "", fmt.Errorf("generate OpenBao snapshot key: %w", err)
		}
		if err := os.Chmod(key, 0600); err != nil {
			return "", err
		}
		paths[i] = key
		recipients[i], err = snapshotPublicKey(ctx, key)
		if err != nil {
			return "", err
		}
	}
	if recipients[0] == recipients[1] {
		return "", fmt.Errorf("duplicate OpenBao snapshot identity")
	}
	custody := SnapshotCustody{PrimaryPath: paths[0], RecoveryPath: paths[1]}
	if opts.SnapshotCustody != nil {
		*opts.SnapshotCustody = custody
	}
	custody.WriteInstructions(out)
	return strings.Join(recipients[:], ","), nil
}

func checkSnapshotRecipients(envPath, expected string) error {
	env, err := config.LoadEnv(envPath)
	if err != nil {
		return err
	}
	if got, _ := env.Get("OPENBAO_SNAPSHOT_AGE_RECIPIENTS"); got != expected {
		return fmt.Errorf("OpenBao snapshot recipients differ from the operator identities")
	}
	return nil
}

// Recheck the reviewed pair without importing either private key into the CLI.
func (p PreparedScaffold) verifySnapshotCustody(ctx context.Context) error {
	envPath := filepath.Join(p.Directory, "clusters", p.Cluster, "cluster-config.env")
	if p.SnapshotCustody == nil {
		return checkSnapshotRecipients(envPath, "")
	}
	dirs, err := snapshotDirectories(p.Directory, p.Destination)
	if err != nil {
		return err
	}
	var recipients [2]string
	for i, key := range []string{p.SnapshotCustody.PrimaryPath, p.SnapshotCustody.RecoveryPath} {
		private := filepath.Dir(key)
		if filepath.Dir(private) != dirs[i] || filepath.Base(key) != "snapshot.agekey" {
			return fmt.Errorf("OpenBao snapshot identity is outside its reviewed location")
		}
		if resolved, err := filepath.EvalSymlinks(key); err != nil || resolved != key {
			return fmt.Errorf("OpenBao snapshot identity is missing or redirected: %s", key)
		}
		if fi, err := os.Lstat(private); err != nil || !fi.IsDir() || fi.Mode().Perm()&0077 != 0 {
			return fmt.Errorf("OpenBao snapshot directory must remain private: %s", private)
		}
		if fi, err := os.Lstat(key); err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0077 != 0 || hasOtherNames(key) {
			return fmt.Errorf("OpenBao snapshot identity must remain private: %s", key)
		}
		recipients[i], err = snapshotPublicKey(ctx, key)
		if err != nil {
			return err
		}
	}
	return checkSnapshotRecipients(envPath, strings.Join(recipients[:], ","))
}
