# Kube-DC CLI

Browser-based authentication CLI for Kube-DC installations, following patterns
from AWS CLI, Google Cloud CLI, and DigitalOcean CLI.

## Features

- **Browser-based OAuth login** - No passwords in terminal
- **Device code login** - Approve headless / SSH login from another device
- **Automatic token refresh** - Short-lived access tokens refresh while the
  cached session remains valid
- **Project context switching** - Keep the selected Project and backing
  namespace aligned
- **kubectx compatible** - Works with existing context workflows
- **Preserves existing kubeconfig** - Never overwrites non-Kube-DC entries
- **Cross-platform** - Linux, macOS, Windows

## Installation

### From Release

```bash
# Linux amd64 (use kube-dc_linux_arm64, kube-dc_darwin_arm64, or
# kube-dc_darwin_amd64 for another platform)
asset=kube-dc_linux_amd64
task_cli_tmp="$(mktemp -d)"
curl -fSL "https://github.com/kube-dc/kube-dc-public/releases/latest/download/${asset}" -o "${task_cli_tmp}/${asset}"
curl -fSL https://github.com/kube-dc/kube-dc-public/releases/latest/download/checksums.txt -o "${task_cli_tmp}/checksums.txt"
if command -v sha256sum >/dev/null; then
  ( cd "${task_cli_tmp}" && grep " ${asset}$" checksums.txt | sha256sum -c - )
else
  ( cd "${task_cli_tmp}" && grep " ${asset}$" checksums.txt | shasum -a 256 -c - )
fi
sudo install -m 0755 "${task_cli_tmp}/${asset}" /usr/local/bin/kube-dc
rm -rf "${task_cli_tmp}"
hash -r
type -a kube-dc
kube-dc version

# Windows (PowerShell)
Invoke-WebRequest -Uri https://github.com/kube-dc/kube-dc-public/releases/latest/download/kube-dc_windows_amd64.exe -OutFile kube-dc.exe
Move-Item kube-dc.exe C:\Windows\System32\
```

### From Source

```bash
cd cli
make install
```

## Quick Start

```bash
# Login to staging
kube-dc login --domain stage.kube-dc.com --org shalb

# Login to production
kube-dc login --domain kube-dc.cloud --org myorg

# Switch project context
kube-dc use stage.kube-dc.com/shalb/demo

# Use kubectl normally
kubectl get pods
```

## Commands

### `kube-dc login`

Authenticate with a Kube-DC server using browser-based OAuth.

```bash
kube-dc login --domain stage.kube-dc.com --org shalb
kube-dc login --domain kube-dc.cloud --org myorg
kube-dc login --domain internal.example.com --org myorg --ca-cert /path/to/ca.crt
```

For a headless machine or SSH session:

```bash
kube-dc login --domain kube-dc.cloud --org myorg --device-code
# Platform administrators can use the same flow:
kube-dc login --domain kube-dc.cloud --admin --device-code
```

Open the displayed URL in a browser on another device, enter the code, and
approve the login. The CLI waits for approval, then caches tokens and configures
kubectl on the machine where the command is running. This is a user login;
it requires browser approval. The normal token refresh handles later kubectl calls.
`--ca-cert` and `--insecure` apply to device login too.

On a fresh installation, login obtains the API CA from
`https://backend.<domain>/.well-known/kube-dc-config` when system trust cannot
verify the API. It verifies the backend's HTTPS certificate, checks that the
metadata names the expected API, verifies that API with the returned CA, and
embeds the CA in kubeconfig. This applies to browser and device login, for both
Organization and admin identities. No CA download or copying is normally needed.

An existing CA is reused when it still verifies the same API endpoint. A stale
CA can be replaced through discovery on the next login. Discovered trust applies
only to the Kubernetes API; it is not added to system trust or the Keycloak
credential cache. Explicit `--ca-cert` remains authoritative. For private HTTPS
installations, supply a trusted bundle containing the required API and Keycloak
CAs. `--insecure` remains an explicit opt-out and skips discovery.

Older backends without discovery continue to work when system roots or an
existing/explicit CA verify the API. Otherwise login reports how to supply a
trusted CA instead of creating a context that cannot connect. See the
[product configuration and rollout guide](../docs/platform/cli-ca-discovery.md).

Keycloak must enable **OAuth 2.0 Device Authorization Grant** on the `kube-dc`
client in the Organization realm, or `kube-dc-admin` in `master` for admin login.
The controller enables it for new and existing tenant clients on reconciliation;
the fleet's `bootstrap/setup-keycloak-oidc.sh` enables it for the admin client
when run. On an existing installation, deploy the updated controller and rerun
the updated bootstrap script, or enable the capability in Keycloak's client
settings. The client attribute is
`"oauth2.device.authorization.grant.enabled": "true"`.

The implementation uses Keycloak's [device authorization endpoint](https://www.keycloak.org/securing-apps/oidc-layers#device-authorization-endpoint)
and follows [RFC 8628](https://www.rfc-editor.org/rfc/rfc8628.html).

Each context runs `kube-dc credential` as kubectl's credential plugin, written
as `command: kube-dc`, which kubectl finds through `PATH`. A program that keeps
its own copy of the CLI somewhere else passes that copy's absolute path, and
login writes the path instead:

```bash
kube-dc login --domain kube-dc.cloud --org myorg \
  --exec-command "$HOME/.config/Kube-DC Desktop/bin/kube-dc"
```

Kube-DC Desktop does this, so kubectl in any terminal runs the app's copy
without a change to `PATH`. The value must be an absolute path to an existing
file (executable, outside Windows); anything else is refused before the browser
opens. Without the flag nothing changes, and a later login without it writes
`kube-dc` again for the contexts it writes.

### `kube-dc registry login <registry>`

Check `kube-dc registry login --help` first. The `v0.9.40-rc3` CLI lacks
this command. If the check fails, use the
**docker login** button in the registry's **Push and pull** card locally.
Keep the resulting command private.

With a CLI that supports registry login, sign Docker in with your current
tenant account before pushing or pulling. Use the registry service name
in the current Project. Newer consoles also show the CLI command.

```bash
kube-dc registry login images
kube-dc registry login images --namespace acme-web --expect-host images-acme-web.example.org
```

The second form checks the exact advertised host before calling Docker.
Use the address shown on your registry. Run `kube-dc use` to change the
active Organization or Project. For a private backend CA, add
`--backend-ca-cert /path/to/ca.pem`. Docker must also trust the registry.

The CLI sends the 15-minute password to Docker over stdin. It never prints
the password or places it in command arguments. Set up a
[Docker credential store](https://docs.docker.com/reference/cli/docker/login/#credential-stores)
before signing in. Without a helper Docker may save the password in its
configuration file. Use `docker logout <host>` to remove that login.

### `kube-dc logout`

Remove cached credentials.

```bash
kube-dc logout
kube-dc logout --server https://api.kube-dc.cloud
kube-dc logout --all
```

### `kube-dc use`

Switch between Organization and Project contexts.

```bash
kube-dc use stage.kube-dc.com/shalb/demo  # Switch to a specific Project
kube-dc use                               # Interactive selection
```

### `kube-dc ns`

Compatibility selector for Project backing namespaces. It changes the namespace
on the current context without changing that context's name, so prefer
`kube-dc use` for normal Project switching.

```bash
kube-dc ns                    # List accessible backing namespaces
kube-dc ns shalb-dev          # Legacy: change only the current namespace
```

### Review installation inputs in the TUI

Open a saved input file in the existing Fleet, Contexts, and New Cluster tabs:

```bash
kube-dc bootstrap --repo ./fleet --config ./site.env --review-only
```

`--review-only` disables installation from New Cluster. You can edit settings,
request read-only discovery, and press **S** to save a private input draft.
Press **q** to return to Fleet, then **q** to exit. Keep credentials in their
dedicated files; the input file stores references, not their contents.

Use **b**/**f** or **Ctrl+u**/**Ctrl+d** to scroll long panels. PgUp/PgDn also
work when the terminal sends those keys. Letters remain text during editing.
SSH discovery uses your agent, SSH configuration, keys, and strict `known_hosts`
checks. With no host-key pin, discovery reads identity first. Verify and enter
the server key or fingerprint, then inspect again to read hardware facts.

Server-disk storage supports up to 16 selected devices. One storage host defaults
to one copy; two or more default to two copies. An explicit replica count and
monitor list survive load and save. Separate several devices on one server with
commas. These lists can be saved and rendered; TUI installation stays blocked
until per-device evidence is supported. Custom device classes and pool layouts
require explicit, reviewed Fleet components.

Provider-class inspection reads the selected target's StorageClass settings.
It does not prove raw-block support, available capacity, or failure tolerance.

### `kube-dc config`

Manage CLI configuration.

```bash
kube-dc config show           # Show current config
kube-dc config get-contexts   # List kube-dc contexts
```

### `kube-dc credential`

Exec credential plugin for kubectl (called automatically by kubectl).

```bash
kube-dc credential --server https://api.kube-dc.cloud
```

## How It Works

### Login Flow

1. CLI starts local HTTP server for OAuth callback
2. Opens browser to Keycloak login page
3. User authenticates in browser
4. Keycloak redirects to local callback with auth code
5. CLI exchanges code for tokens (using PKCE)
6. Tokens cached to `~/.kube-dc/credentials/`
7. Kubeconfig updated with exec credential plugin

### kubectl Integration

The CLI configures kubectl to use the `kube-dc credential` command as an exec credential plugin:

```yaml
users:
- name: kube-dc@shalb
  user:
    exec:
      apiVersion: client.authentication.k8s.io/v1
      command: kube-dc
      args: ["credential", "--server", "https://api.kube-dc.cloud"]
```

Every kubectl command triggers the credential plugin, which:
1. Returns cached token if still valid
2. Automatically refreshes token using refresh_token if expired
3. Prompts for login again when the identity-provider session can no longer
   refresh

### kubectx Compatibility

Contexts are named `kube-dc/{domain}/{organization}/{project}` so installations
with the same Organization and Project names remain unambiguous:

```bash
$ kubectx
minikube
production-aws
kube-dc/stage.kube-dc.com/shalb/demo
kube-dc/stage.kube-dc.com/shalb/dev

$ kubectx kube-dc/stage.kube-dc.com/shalb/demo
Switched to context "kube-dc/stage.kube-dc.com/shalb/demo".
```

## File Locations

| Path | Purpose |
|------|---------|
| `~/.kube/config` | Kubeconfig (Kube-DC entries merged) |
| `~/.kube-dc/config.yaml` | CLI configuration |
| `~/.kube-dc/credentials/` | Cached tokens (0600 permissions) |

## For programs

`kube-dc version -o json` prints one JSON object. A program checks it before it
uses this binary:

```json
{"version":"v0.9.41","sessionApiVersions":["session.kube-dc.com/v1"]}
```

`sessionApiVersions` lists the `kube-dc session` contracts the binary speaks. A
`kube-dc` that does not know `-o json` exits with an error and is too old for
`kube-dc session`. See `kube-dc session --help` for the commands and exit codes.

## Development

```bash
# Build
cd cli
go build -o kube-dc ./cmd/kube-dc

# Test
go test ./...

# Run
./kube-dc version
```

## Release Process

### Creating a New Release

The CLI source is maintained in the product repository and deliberately mirrored
to `kube-dc/kube-dc-public`. There is no automatic source-sync workflow. The CLI,
its version-matched starter, and the cloud-shell image are one release sequence:

1. Update and test `cli/` in the product repository. From `cli/`, run
   `make release-snapshot` with GoReleaser v2.20.7. This replaces the local
   `dist/` directory, builds the six binaries and checks the updater's file
   names and SHA-256 checksums. The snapshot uses a development version
   and does not publish a release.
2. Select the CLI and bundle versions together in
   `cicd/release/starter-release-set.yaml`. Review the coordinated
   CLI and cloud-shell inputs in `cicd/release/release-set.yaml`.
3. Mirror the release script's allowlisted public surface, commit both
   repositories, and make sure both clean `main` branches match their origins.
4. Run `cicd/release/release --cli` from the product repository and review the
   dry-run preflight. After release approval, add `--publish` to publish the
   version-matched starter candidate and push the public CLI tag.
5. Wait for GoReleaser to publish the binaries, then rebuild and pin the
   cloud-shell image against that immutable CLI release.

The release preflight refuses dirty or divergent mirror trees and existing tags.
Do not create the normal release tag by hand ahead of it.

### Release Artifacts

Binaries are published to: https://github.com/kube-dc/kube-dc-public/releases

| Platform | Binary |
|----------|--------|
| Linux (amd64) | `kube-dc_linux_amd64` |
| Linux (arm64) | `kube-dc_linux_arm64` |
| macOS (Intel) | `kube-dc_darwin_amd64` |
| macOS (Apple Silicon) | `kube-dc_darwin_arm64` |
| Windows (amd64) | `kube-dc_windows_amd64.exe` |
| Windows (arm64) | `kube-dc_windows_arm64.exe` |

### Version History

| Version | Changes |
|---------|---------|
| v0.2.2 | Offline access tokens (30-day sessions), fix error messages |
| v0.2.1 | Raw binary releases |
| v0.2.0 | Initial release with browser OAuth |

## See Also

- [PRD: Kube-DC CLI](../docs/prd/kube-dc-cli.md) - Detailed product requirements
- [kubelogin](https://github.com/int128/kubelogin) - Similar OIDC login tool
- [AWS CLI SSO](https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-sso.html)
