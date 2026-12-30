import {
  HostedMcpFlowDiagram,
  McpAppRegistrationDiagram,
  McpReadOnlyDiagram,
} from '@site/src/components/Diagram/HostedMcpDiagrams';

# Hosted MCP endpoint

This page is for operators who run a Kube-DC installation. After you read it,
you can enable the hosted Model Context Protocol (MCP) endpoint, control which
AI apps can register, make read-only sessions read-only in Kubernetes, and
monitor the endpoint.

The hosted MCP endpoint lets AI apps, such as Claude, VS Code, Cursor, and
ChatGPT, work in an Organization. An app connects to
`https://<backend-host>/mcp/<organization>`, the user signs in on the
Organization's Keycloak realm, and every tool runs with that user's own
Kubernetes permissions. Current Fleet templates enable the endpoint by
default. Set `KUBE_DC_BACKEND_MCP_ENABLED=false` to omit it, or set
`backend.mcp.enabled: false` in the effective chart values. Check the
pinned chart and cluster overrides on an existing installation. Verify
`backend.mcp.enforceReadOnly` before relying on Kubernetes enforcement.

## How it works

The endpoint runs the MCP server of the backend image in its own Deployment,
`kube-dc-backend-mcp`. It uses Streamable HTTP without sessions, so it scales
like the API. It has no Kubernetes rights of its own.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart TD
  accTitle: Hosted MCP sign-in and tool call
  accDescr: The app signs in on the Organization realm and calls the endpoint. The endpoint exchanges the token for a token of the same user and calls Kubernetes and the backend, then writes an audit event.
  App[AI app] <-->|sign in, token| Realm[Organization realm]
  App -->|tool call| MCP[MCP endpoint /mcp/organization]
  MCP <-->|token exchange, client kube-dc-mcp| Realm
  MCP --> K8s[Kubernetes API: user's own RBAC]
  MCP --> BE[kube-dc backend]
  MCP --> Audit[Audit store: service mcp]
```

</details>

<HostedMcpFlowDiagram />

The endpoint works in these steps:

1. It publishes OAuth Protected Resource Metadata (RFC 9728) that names the
   Organization's realm.
2. It accepts a token only from that realm, with the endpoint's URL in the
   audience and the `kube-dc:mcp` scope.
3. It never forwards the app's token to Kubernetes. The realm's confidential
   client `kube-dc-mcp` exchanges it (OAuth token exchange, RFC 8693) for a
   token of the same user. RBAC and the Kubernetes audit log see the person.
4. It caches the exchanged token until 30 seconds before the token expires.
5. It writes every tool call as an audit event in the backend's audit store
   (`backend.audit`): service `mcp`, the tool name as the action, the person,
   the app, and the Project. The app name comes from the manager's ConfigMap
   `kube-dc-mcp-app-names`.

The endpoint has three URL forms:

| URL | Use |
|---|---|
| `/mcp/<organization>` | All tools, for the whole Organization. |
| `/mcp/<organization>/<project>` | All tools, with `<project>` as the default for every tool's Project argument. It has its own Protected Resource Metadata and accepts the Organization's token. |
| Either URL followed by `/read_only` | Read tools only. The metadata lists only the `kube-dc:mcp:read` scope. A token with only that scope is refused on a full URL with `insufficient_scope`. |
| `/mcp` | The public docs endpoint: only `search_docs` and `get_doc`, no sign-in. Its instructions tell an app to connect to `/mcp/<organization>` to work in an Organization. |

### Public docs endpoint and discovery

The bare MCP URL (`https://<backend-host>/mcp`) serves the documentation
tools without a sign-in, so an agent can learn the platform before a user
connects their Organization. It changes nothing and reads no cluster data.
Its Server Card is at `/mcp/server-card` and at
`/.well-known/mcp/server-card.json` on the backend host. The per-address
rate limit applies.

The docs come from the docs site's `llms-full.txt`. The server reads
`MCP_DOCS_URL` (default `https://docs.kube-dc.com/llms-full.txt`), keeps it
for an hour, and keeps the last copy when a read fails. On an installation
without internet access, point `MCP_DOCS_URL` at a mirror, or set it to `off`
to remove the docs tools and the public endpoint. Hiding **AI apps** in the
admin console's sections hides the public endpoint too.

The server instructions and tool descriptions steer apps to the platform
defaults: managed services for databases, caches, and queues (development plan
unless the user asks for production or HA), web traffic through the shared
Gateway (a `ClusterIP` Service with `expose-route`, no EIP), and public IPv4
only on request. `create_managed_service` uses the backend's own create path
with the user's exchanged token: the price quote
(`/api/billing/managed-quote`), the order check, and then the ServiceBinding.
`whoami` reports the `base_domain` of `master-config`, which is the domain of
route hostnames.

### Tools

Use `tools/list` on the selected URL to discover its tools. The tool set depends on the backend version and the session. Older versions can expose separate `search_docs` and `get_doc` tools and omit `wait`. The `vm_ssh` tool groups managed SSH actions. [Set up and use managed VM SSH](managed-vm-ssh.md#create-and-connect-through-hosted-mcp)

| Group | Tools |
|---|---|
| Read | `whoami`, `list`, `get_vm`, `get_quota`, `get_logs`, `get_resources`, `rollout_status`, `wait`, `list_secrets`, `search_docs` |
| Projects and VMs | `create_project`, `create_vm`, `vm_ssh`, `vm_power`, `expose_vm`, `create_disk`, `attach_disk`, `detach_disk`, `create_snapshot`, `restore_snapshot` |
| Managed clusters | `create_cluster`, `get_kubeconfig` |
| Networking and storage | `create_floating_ip`, `create_external_ip`, `create_bucket` |
| Apps and services | `deploy_app`, `create_managed_service`, `backup_service`, `restore_backup`, `create_secret`, `run_job`, `schedule_job`, `restart`, `rollback`, `apply_manifest`, `extend_preview`, `create_webhook` |
| GitHub and registry | `connect_repository`, `registry_login` |
| Delete | `delete` |

`get_resources` masks Secret values unless the caller asks to reveal them. A
reveal is audited and is not available on a read-only URL.

On signed-in URLs, `search_docs` handles both searches by `query` and page
reads by `path`. Older clients can still call `get_doc`.

The [wait tool](/cloud/mcp-for-administrators#waiting-for-a-resource)
checks one resource every five seconds for up to ten minutes. Each replica
accepts up to five concurrent waits per user in an Organization, 20 per
Organization and 100 in total. Clients that supply a progress token receive server-sent events.
Allow streaming through any proxy on the path. The chart sets both MCP
route timeouts to `backend.mcp.requestTimeout` (default `660s`). When you
provide the route separately, allow the same time for a wait and its
authentication. The caller's session must remain valid throughout the wait.

Read-only URLs also get `query`. The agent sends a short JavaScript program
that calls the read tools as `kube.<tool>(args)` and returns only its answer,
instead of passing each full result through the model. The program runs in
a QuickJS (WebAssembly) sandbox in the backend: no network, files or
modules, at most 10 s, 50 tool calls, 2 MiB read and a 256 KiB result, and
2 programs at once per organization. Its tool calls use the session's
read-only token, like any other call on that URL. Call `wait` directly
outside the script.

To read less, `get_logs` takes `grep`, `sinceSeconds` and `previous`;
`get_resources` and `list` take `fields` (dotted paths such as
`status.phase`); and `list` takes `project: "*"` for every project. For
`connect_repository` and `registry_login`, see
[GitHub App](github-app.md).

## Manage VPN access

Use the [manage-vpn skill](https://github.com/kube-dc/kube-dc-public/tree/main/skills/manage-vpn) or read `kube-dc://skill/manage-vpn` on the signed-in endpoint. The VPN lists cover the Organization even on a Project URL.

- Members can call `list` with `kind: vpn_gateways` to check their access or `kind: vpn_devices` to check device status. Both work in read-only sessions. Device results omit private keys and profiles.
- Organization administrators can call `list` with `kind: vpn_admin` to see gateway settings, attached Projects and available options. On a write-enabled endpoint, use `apply_manifest` with an explicit `vpnOperation` of `create`, `update` or `attach`. Attaching a Project does not grant a member access by itself.
- For updates, copy the gateway’s `resourceVersion` to `manifest.metadata.resourceVersion` and `editVersion` to the top-level `vpnEditVersion`. Review any conflict before retrying. Read `kube-dc://skill/manage-vpn/references/gateways.md` for examples.

## App registration

AI apps register in each Organization realm. The manager sets the rules for
every realm:

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart TD
  accTitle: How AI apps register in an Organization realm
  accDescr: Client ID metadata, pre-registered apps, and dynamic registration all end in the Organization realm under manager limits.
  C[Client ID metadata: host in cimdClientDomains] --> R[Organization realm: at most 200 apps, no claim mappers]
  P[Pre-registered: preregisteredApps] --> R
  D[Dynamic registration: redirect host in trustedRedirectHosts] --> R
```

</details>

<McpAppRegistrationDiagram />

The three ways have these rules:

| Way | Rules |
|---|---|
| Client ID Metadata Documents | The metadata URL must be on a host in `backend.mcp.cimdClientDomains`. Default: `claude.ai`, `vscode.dev`, `code.visualstudio.com`, `antigravity.google`. |
| Pre-registered apps | `backend.mcp.preregisteredApps` are created in every realm under their metadata URL, because Keycloak cannot read their metadata document. Defaults: ChatGPT (`private_key_jwt` against its JWKS) and Codex (public client with PKCE). |
| Dynamic Client Registration | Every redirect URI must be on a host in `backend.mcp.trustedRedirectHosts`. Default: `localhost`, `127.0.0.1`, `claude.ai`, `claude.com`, `chatgpt.com`, `vscode.dev`, `cursor.com`, `www.cursor.com`, `anysphere.cursor-mcp` (the Cursor desktop callback), `global.consent.azure-apim.net` (Copilot Studio), and `callback.mistral.ai` (Le Chat). The app gets a consent screen, no claim mappers, and only the default scopes plus `kube-dc:mcp` and `kube-dc:mcp:read`. A realm holds at most 200 registered apps. |

Registered apps never get claim mappers. Only the platform's own client adds
the `org` claim that makes a token a Kubernetes credential.

For each realm, the manager creates the `kube-dc:mcp` and `kube-dc:mcp:read`
client scopes, the `kube-dc-mcp` client and its secret, and the registration
rules. It stores the client secrets in the Secret `kube-dc-mcp-requesters` in
the platform namespace, with one key for each Organization. It adds
`kube-dc:mcp:read` to every realm as a default optional scope, and to every app
that already has `kube-dc:mcp`.

## Settings in the admin console

**Platform settings → Integrations → AI assistants** shows the endpoint and its
URL forms, and lets a superadmin edit the client lists without a release:

- **Allowed redirect hosts** and **Client ID metadata domains (CIMD)**: host
  names only, no wildcards; IP addresses only `127.0.0.1`.
- **Pre-registered apps** (apps that cannot register themselves, such as
  ChatGPT and Codex): their client ID is their metadata URL.

Each list either follows the chart (`backend.mcp.trustedRedirectHosts`,
`cimdClientDomains`, `preregisteredApps`) or is set in the console; **Back to
Fleet** returns it to the chart. A change re-syncs every organization realm once
(within a minute). Widening a list asks for confirmation. The page also lists
an organization's connected AI apps and revokes them.

Whether the endpoint runs (`backend.mcp.enabled`) and read-only enforcement
(`backend.mcp.enforceReadOnly`) stay chart settings. Providers can hide the
endpoint from their tenants under **Branding & features** (section *AI
assistants*): the console hides it and the endpoint answers 404 to them.

The page's **Prerequisites** panel checks what the endpoint depends on:

| Check | Fix when missing |
|---|---|
| Hosted MCP endpoint deployed and ready | `backend.mcp.enabled: true` |
| Keycloak `cimd` feature | Append `cimd` to `KEYCLOAK_FEATURES` and restart Keycloak |
| Audit store admits the MCP pods | Add `app.kubernetes.io/name=kube-dc-backend-mcp` to the `loki-audit` NetworkPolicy |
| Console login (backend may impersonate in organization realms) | A manager with the impersonation grant (each realm re-syncs once) |
| Backend hostname | `backend.gateway.hostname` |

## Enable the endpoint

Use these steps for a new Fleet installation or to enable the endpoint on a
cluster that previously disabled it.

1. Use Keycloak 26.6 or later with the experimental feature `cimd`. Add
   `cimd` to the features that the installation already enables. Do not
   replace the list, or you lose features such as
   `admin-fine-grained-authz:v1`. With Fleet, set `KEYCLOAK_FEATURES` in
   `cluster-config.env`, for example:

   ```bash
   KEYCLOAK_FEATURES=organization,cimd
   ```

   Do not add `preview`. It turns on Keycloak's legacy token exchange, with
   which anyone who holds an access token can get a refresh token.

   Keycloak restarts one time.

2. Check the effective values for the chart version in Fleet.

   ```yaml
   backend:
     mcp:
       enabled: true
       # publicURL: https://backend.<domain>/mcp     (default)
       # replicaCount: 2
       # requestTimeout: "660s"
       # metricsPort: 9464
       # rateLimit: { perUser: 600, perAddress: 1200 } # requests a minute
       # trustedRedirectHosts, cimdClientDomains, preregisteredApps: chart defaults
   ```

   The backend's HTTPRoute routes the default URL (`/mcp` and
   `/.well-known/oauth-protected-resource/mcp`). A URL on another host needs a
   Gateway listener, a certificate, and its own route. The chart refuses a
   `publicURL` that is not `https`, or that has a query or a trailing slash.

   The `vm_ssh` tool sends the exchanged user token to the tenant API over verified HTTPS. When `backend.gateway.hostname` is set, the chart uses it for `MCP_VM_SSH_BACKEND_URL`. Without that setting, the adapter uses the HTTPS origin of `MCP_PUBLIC_URL`, which must also serve `/api/vm-ssh`. Make sure the MCP Pod can reach the hostname and trusts its issuing CA. A failed certificate or hostname check stops the call.

3. Wait for the manager. It configures every Organization realm on its next
   reconcile, and the Secret `kube-dc-mcp-requesters` gets one key for each
   Organization. When a manager upgrade changes the realm setup, the manager
   configures every realm again on its next reconcile.

4. If a NetworkPolicy protects the audit Loki, admit
   `app.kubernetes.io/name: kube-dc-backend-mcp` next to the backend.
   Otherwise tool calls are not audited, and `KubeDcMcpAuditNotWritten` fires.

## Make read-only sessions read-only in Kubernetes

The MCP server enforces read-only URLs: it offers only read tools. With
`backend.mcp.enforceReadOnly: true`, the default, Kubernetes also rejects
changes from these sessions. The manager and the backend must come from the
same chart version.

<details data-github-only>
<summary>Diagram source for GitHub</summary>

```mermaid
flowchart LR
  accTitle: Kubernetes-enforced read-only sessions
  accDescr: The read-only token carries kube_dc_access=read, an OpenIDConnect copies it to the user extra, and an admission policy rejects changes.
  U[read_only URL] --> S[MCP server: read tools only]
  S --> X[Token exchange: aud kube-dc-mcp-read, kube_dc_access=read]
  X --> O[OpenIDConnect mcp-read.org: claim to user extra]
  O --> V[ValidatingAdmissionPolicy kube-dc-mcp-read-only]
  V --> K[Kubernetes API: reads only]
```

</details>

<McpReadOnlyDiagram />

With the setting on:

- A read-only session exchanges its token for the audience `kube-dc-mcp-read`
  with the scope `kube-dc:mcp-session-read`. This adds the claim
  `kube_dc_access=read`. The manager creates that client and scope in every
  realm.
- A second OpenIDConnect for each realm, `mcp-read.<organization>`, uses the
  realm's settings but accepts only that audience. It copies the claim to the
  user's extra, `gardener.cloud/user/kube_dc_access`. The realm's own
  OpenIDConnect and the `kube-dc` audience do not change, so no other token is
  affected.
- The ValidatingAdmissionPolicy `kube-dc-mcp-read-only` denies `CREATE`,
  `UPDATE`, `DELETE`, and `CONNECT` (exec, attach, port-forward) for a request
  with that extra.
- The MCP server fails closed. Without the read token, it refuses the session.
  It never uses a full token instead.

To check the setup, run these commands:

```bash
kubectl get openidconnect mcp-read.<organization>
kubectl get validatingadmissionpolicy kube-dc-mcp-read-only
```

To roll back, set `enforceReadOnly: false`. The manager stops creating the
entries, and removes them when it starts again.

## Operations

### Metrics and alerts

The MCP pods serve metrics on the port `metrics` (9464):

| Metric | Labels |
|---|---|
| `kube_dc_mcp_requests_total` | `status` |
| `kube_dc_mcp_request_duration_seconds` | `status` |
| `kube_dc_mcp_tool_calls_total` | `tool`, `result`, `access` |
| `kube_dc_mcp_tool_duration_seconds` | `tool`, `result` |
| `kube_dc_mcp_token_exchange_failures_total` | None |
| `kube_dc_mcp_auth_denied_total` | `status` (401, 403, or 429) |
| `kube_dc_mcp_audit_failures_total` | None |

With `backend.metrics.serviceMonitor.enabled` (default `true`), the chart adds
a ServiceMonitor and these warning alerts:

| Alert | Fires when |
|---|---|
| `KubeDcMcpNoMetrics` | Prometheus scrapes no ready MCP pod for 15 minutes. |
| `KubeDcMcpServerErrors` | More than 5% of requests answer 500 for 10 minutes. |
| `KubeDcMcpTokenExchangeFailing` | Token exchanges fail for 15 minutes. Check the realm's `kube-dc-mcp` client and the `kube-dc-mcp-requesters` Secret. |
| `KubeDcMcpAuditNotWritten` | Audit events could not be written in the last 15 minutes. Check the Loki NetworkPolicy and `LOKI_PUSH_URL`. |
| `KubeDcMcpToolErrors` | More than 20% of tool calls fail over 30 minutes, with more than 20 calls. |

### Rate limits

The server limits requests for each person and app, and for each client
address. The defaults are 600 and 1,200 requests a minute. Change them with
`backend.mcp.rateLimit`. A refused request gets HTTP 429 with `Retry-After`.

### Audit

The audit store receives every tool call (service `mcp`, the tool name as the
action) and every refused token (action `auth.denied`). Refused tokens are
recorded at most one time a minute for each Organization and address.

### Revoke an app

When you revoke an app in the realm, its sign-ins stop at once. Tokens that
the app already holds stay valid until they expire. The default is the
realm's access token lifespan, 15 minutes. Exchanged Kubernetes tokens also
stay valid until they expire.

## Verify the endpoint

To check a working endpoint:

- `curl https://<backend-host>/.well-known/oauth-protected-resource/mcp/<organization>`
  names `https://<keycloak-host>/realms/<organization>`.
- An unauthenticated `POST https://<backend-host>/mcp/<organization>` answers
  401 with `WWW-Authenticate: Bearer resource_metadata="<url>", scope="kube-dc:mcp"`.
- `kubectl -n kube-dc get pods -l app.kubernetes.io/component=mcp` shows the
  replicas as ready. The chart runs two replicas with a PodDisruptionBudget of
  `minAvailable: 1`.
- After a tool call, the Project's audit log in the console
  (**Security** → **Audit**) shows an `mcp` event that names the app.

## Protocol support

The server supports MCP revisions 2026-07-28 (stateless, with a per-request
envelope and `server/discover`), 2025-11-25, 2025-06-18, and 2025-03-26. It
uses the official TypeScript SDK v2 (`@modelcontextprotocol/server`). One URL
serves both:

- A 2025 request gets a separate server instance for each request, with JSON
  answers.
- A 2026-07-28 request goes through the SDK's per-request handler and is never
  streamed.

CORS allows the `Mcp-Method` and `Mcp-Name` headers of browser clients.
Keycloak's MCP support (Client ID Metadata Documents and resource indicators)
is experimental upstream. Pin the Keycloak version for each release.
