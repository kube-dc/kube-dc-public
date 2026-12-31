package clusterinit

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
	"sigs.k8s.io/yaml"
)

const openBaoModeKey = "OPENBAO_TLS_MODE"

// The opt-in is an explicit part of the reviewed plan. An inherited pin,
// a clone source, or a CLI predating this switch must never enable it.
func validateOpenBaoSelection(mode Mode, sets map[string]string) error {
	if value, ok := sets[openBaoModeKey]; ok && (mode != ModeInstall || value != "only") {
		return fmt.Errorf("fresh installs accept --set OPENBAO_TLS_MODE=only. Migrate existing OpenBao listeners in stages")
	}
	for _, key := range []string{"OPENBAO_MANUAL_UNSEAL", "OPENBAO_SNAPSHOT_AGE_RECIPIENTS", "OPENBAO_SNAPSHOT_AGE_IMAGE"} {
		if _, ok := sets[key]; ok {
			return fmt.Errorf("--set %s is managed by the OpenBao installer", key)
		}
	}
	return nil
}

func (p *Plan) checkOpenBaoSelection(sets map[string]string) error {
	if err := validateOpenBaoSelection(p.Mode, sets); err != nil {
		return err
	}
	if p.OpenBaoTLSSnapshots != (sets[openBaoModeKey] == "only") {
		return fmt.Errorf("the saved plan does not match the OpenBao TLS and backup selection. Run bootstrap init --dry-run again")
	}
	return nil
}

var snapshotImagePin = regexp.MustCompile(`^[^@\s]+:[^@/:\s]+@sha256:[0-9a-f]{64}$`)

// A retry can reuse a committed overlay without running add-cluster again.
// Check the actual selection before treating that overlay as a completed step.
func checkOpenBaoOverlay(clusterDir string) error {
	env, err := config.LoadEnv(filepath.Join(clusterDir, "cluster-config.env"))
	if err != nil {
		return err
	}
	pair := strings.Split(env.GetOr("OPENBAO_SNAPSHOT_AGE_RECIPIENTS", ""), ",")
	if len(pair) != 2 || !snapshotRecipient.MatchString(pair[0]) || !snapshotRecipient.MatchString(pair[1]) || pair[0] == pair[1] ||
		!snapshotImagePin.MatchString(env.GetOr("OPENBAO_SNAPSHOT_AGE_IMAGE", "")) ||
		env.GetOr(openBaoModeKey, "") != "only" || env.GetOr("OPENBAO_MANUAL_UNSEAL", "") != "true" {
		return fmt.Errorf("expected TLS-only OpenBao with manual unseal, two distinct snapshot recipients and a digest-pinned encryptor")
	}
	raw, err := os.ReadFile(filepath.Join(clusterDir, "platform.yaml"))
	if err != nil {
		return err
	}
	var platform struct {
		Spec struct {
			Components []string `json:"components"`
		} `json:"spec"`
	}
	if err := yaml.Unmarshal(raw, &platform); err != nil {
		return err
	}
	for _, component := range []string{"tls", "tls-clients", "snapshot-encryption"} {
		if !slices.Contains(platform.Spec.Components, "./openbao/components/"+component) {
			return fmt.Errorf("platform.yaml is missing the OpenBao component %s", component)
		}
	}
	return nil
}
