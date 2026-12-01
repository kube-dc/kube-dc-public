package openbao

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
)

// CreateRGWToken provisions the isolated Transit engine and issues a periodic
// orphan credential. Only the credential is returned on stdout. Both the root
// token and the new credential stay out of exec arguments and diagnostics.
func (c *Client) CreateRGWToken(ctx context.Context, root []byte) ([]byte, error) {
	if err := ports.BeforeMutation(ctx); err != nil {
		return nil, err
	}
	pod, err := c.activePodCached(ctx)
	if err != nil {
		return nil, fmt.Errorf("locate active OpenBao pod: %w", err)
	}
	stdin, scrub := normalizeExecStdin(root)
	defer scrub()
	// A dropped stream can have issued a token without returning it. Let
	// that unused token expire and retry the installation, never retry the
	// non-idempotent token create inside the transport.
	out, err := c.k8s.PodExecViaKubectl(ctx, openbaoNamespace, pod, []string{"sh", "-ec", createRGWTokenScript}, stdin)
	defer zeroBytes(out)
	token := bytes.TrimSpace(out)
	if err != nil || len(token) < 16 || bytes.IndexAny(token, " \r\n\t") >= 0 {
		return nil, errors.New("OpenBao could not issue and renew the RGW credential")
	}
	return bytes.Clone(token), nil
}

const createRGWTokenScript = `
IFS= read -r VAULT_TOKEN
export VAULT_TOKEN
unset VAULT_NAMESPACE BAO_NAMESPACE
ensure_namespace() {
    bao read "sys/namespaces/$1" >/dev/null 2>&1 ||
        bao namespace create "$1" >/dev/null 2>&1 ||
        bao read "sys/namespaces/$1" >/dev/null 2>&1
}
ensure_namespace kube-dc
export VAULT_NAMESPACE=kube-dc
ensure_namespace rgw-sse-s3
export VAULT_NAMESPACE=kube-dc/rgw-sse-s3
if ! bao read sys/mounts/transit >/dev/null 2>&1; then
    bao secrets enable -path=transit transit >/dev/null 2>&1 ||
        bao read sys/mounts/transit >/dev/null 2>&1
fi
test "$(bao read -field=type sys/mounts/transit 2>/dev/null)" = transit
bao policy write rgw-sse-s3 - >/dev/null 2>&1 <<'POLICY'
path "transit/keys/*" {
  capabilities = ["create", "update"]
  denied_parameters = { "exportable" = [], "allow_plaintext_backup" = [] }
}
path "transit/keys/+/config" { capabilities = ["deny"] }
path "transit/keys/+/rotate" { capabilities = ["deny"] }
path "transit/keys/+/trim" { capabilities = ["deny"] }
path "transit/datakey/plaintext/*" { capabilities = ["update"] }
path "transit/decrypt/*" { capabilities = ["update"] }
path "auth/token/lookup-self" { capabilities = ["read"] }
path "auth/token/renew-self" { capabilities = ["update"] }
POLICY
rgw=$(bao token create -field=token -orphan -period=24h -no-default-policy -policy=rgw-sse-s3 -display-name=rgw-sse-s3 2>/dev/null)
VAULT_TOKEN="$rgw" bao write -f auth/token/renew-self >/dev/null 2>&1
printf '%s\n' "$rgw"
`
