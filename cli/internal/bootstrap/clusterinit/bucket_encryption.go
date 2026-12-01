package clusterinit

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
)

const bucketEncryptionBootstrap = "KUBE_DC_RGW_SSE_S3_BOOTSTRAP"

var bucketEncryptionComponents = []SiteComponent{
	{Layer: "infra-object-storage", Path: "infrastructure/object-storage/components/rgw-sse-s3-bootstrap"},
	{Layer: "platform", Path: "platform/kube-dc/components/bucket-encryption-bootstrap"},
}

func markBucketEncryptionBootstrap(repo, clusterDir string) error {
	// An older Starter can be installed by a newer CLI. The credential
	// component is shipped with a manager that supports claim encryption.
	for _, component := range bucketEncryptionComponents {
		if _, err := os.Stat(filepath.Join(repo, component.Path, "kustomization.yaml")); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
	}
	env, err := config.LoadEnv(filepath.Join(clusterDir, "cluster-config.env"))
	if err != nil {
		return err
	}
	env.Set(bucketEncryptionBootstrap, "true")
	return env.Write("")
}

// BucketEncryptionBootstrap checks the installer-owned marker on a Rook
// installation. Handwritten and adopted overlays have no marker.
func BucketEncryptionBootstrap(repo, cluster string) (bool, error) {
	body, err := os.ReadFile(filepath.Join(repo, "clusters", cluster, "cluster-config.env"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return envValue(string(body), bucketEncryptionBootstrap) == "true", err
}

// WriteBucketEncryption attaches the components after OpenBao has issued the
// credential. It uses the same component composition as the installer.
func WriteBucketEncryption(repo, cluster string, out io.Writer) error {
	return WriteSiteComponents(repo, cluster, bucketEncryptionComponents, out)
}
