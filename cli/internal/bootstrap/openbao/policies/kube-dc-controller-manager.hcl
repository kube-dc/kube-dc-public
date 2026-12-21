# Cross-Organization admin policy for kube-dc-controller-manager.
#
# Source of truth for the controller-tier OpenBao policy. Embedded
# into the kube-dc CLI binary via //go:embed in
# cli/internal/bootstrap/openbao/policies.go; applied to OpenBao by
# bootstrap_openbao_setup_controller_auth + by init Phase C.
#
# To extend (new M2 PKI / M3 Transit / M4 Database paths), edit this
# file. The CLI's tests assert specific path entries exist — tighten
# those first if you're widening grants.

# --- root namespace: create + manage child namespaces (Organizations)
path "sys/namespaces"           { capabilities = ["list"] }
path "sys/namespaces/*"         { capabilities = ["create","read","update","delete","list"] }

# --- root namespace: platform-root PKI (M2 Certificate Manager).
# Lives outside any Org namespace; signed by it, every per-Org pki_int
# intermediate gets a chain back to this root. EnsurePlatformRoot creates
# the mount on first private-cert request and generates the self-signed
# root CA inside it; the controller never re-issues the root.
#
# `sudo` is required on sys/mounts to enable any new engine in OpenBao
# (root-protected operation). The `pki_platform_root/*` glob covers
# /root/generate/internal, /root/sign-intermediate, /cert/ca, and
# /config/* — every API path EnsurePlatformRoot + the per-Org
# EnsureOrgIntermediate's CSR signing touch.
path "sys/mounts/pki_platform_root"   { capabilities = ["create","read","update","delete","sudo"] }
path "pki_platform_root/*"            { capabilities = ["create","read","update","delete","list"] }

# --- inside ANY child namespace (`+` is the single-segment glob)
# Mounts: enable / disable / tune KV, transit, PKI, database engines.
# read on the bare path also enables `sys/mounts` listing for the SDK.
path "+/sys/mounts"             { capabilities = ["read","list"] }
path "+/sys/mounts/*"           { capabilities = ["create","read","update","delete","list","sudo"] }
# Auth methods: enable / disable / configure kubernetes, oidc. Enabling
# auth methods is a root-protected operation in Vault/OpenBao, so the
# policy needs `sudo` capability — without it, `sys/auth/<method>`
# PUT returns 403 even with create+update.
path "+/sys/auth"               { capabilities = ["read","list"] }
path "+/sys/auth/*"             { capabilities = ["create","read","update","delete","list","sudo"] }
# Auth method config + roles (any mount, any role).
path "+/auth/+/config"          { capabilities = ["create","read","update"] }
path "+/auth/+/role"            { capabilities = ["list"] }
path "+/auth/+/role/*"          { capabilities = ["create","read","update","delete","list"] }
# Policies inside the child namespace.
path "+/sys/policies/acl"       { capabilities = ["list"] }
path "+/sys/policies/acl/*"     { capabilities = ["create","read","update","delete","list"] }
# Legacy policy paths (older OpenBao versions write here too).
path "+/sys/policy"             { capabilities = ["list"] }
path "+/sys/policy/*"           { capabilities = ["create","read","update","delete","list"] }
# KV v2: metadata + data paths for project mounts.
# Note: OpenBao policy `+` is a WHOLE-segment glob — it cannot do
# `kv-+` prefix matching ("kv-envoy" is not a separate segment from
# `kv-`). So we glob both mount-name segments with `+`. Reasonable
# blast radius for the cross-Org controller-manager: it already has
# create on `sys/mounts/*` so it could create any mount it likes.
path "+/+/data/*"               { capabilities = ["create","read","update","delete","list"] }
path "+/+/metadata"             { capabilities = ["list"] }
path "+/+/metadata/*"           { capabilities = ["create","read","update","delete","list"] }
path "+/+/delete/*"             { capabilities = ["update"] }
path "+/+/undelete/*"           { capabilities = ["update"] }
path "+/+/destroy/*"            { capabilities = ["update"] }
# Only the UID-bound Project GitOps coordinator may use these credentials.
# The provisioning manager configures mounts and roles without data access.
path "+/+/data/_kdc_gitops/*"     { capabilities = ["deny"] }
path "+/+/metadata/_kdc_gitops/*" { capabilities = ["deny"] }
path "+/+/delete/_kdc_gitops/*"   { capabilities = ["deny"] }
path "+/+/undelete/_kdc_gitops/*" { capabilities = ["deny"] }
path "+/+/destroy/_kdc_gitops/*"  { capabilities = ["deny"] }

# Reserved managed-service credentials (kube-dc-svc-*): this controller must
# NOT write them, in any Org or mount.
#
# Why a deny rather than tenant policy: the tenant roles are already narrowed
# to read-only on this prefix, but THIS token is not a tenant token. A tenant
# who creates a ManagedSecret named kube-dc-svc-<x> would otherwise have the
# manager write that credential on their behalf, and External Secrets would
# project the result to the application. The narrowing has to be here, on the
# writer, because that is the identity actually performing the write.
#
# Precedence: deny always wins, and these patterns outrank the broad +/+/...
# rules above -- they tie on first-wildcard position, trailing glob and
# +-segment count, and win on being the longer path.
#
# Consequence, deliberate: NOTHING can write these paths today. The
# managed-services publisher gets its own OpenBao identity scoped to this
# prefix; publication must not be routed back through this token.
path "+/+/data/kube-dc-svc-*"     { capabilities = ["deny"] }
path "+/+/metadata/kube-dc-svc-*" { capabilities = ["deny"] }
path "+/+/delete/kube-dc-svc-*"   { capabilities = ["deny"] }
path "+/+/undelete/kube-dc-svc-*" { capabilities = ["deny"] }
path "+/+/destroy/kube-dc-svc-*"  { capabilities = ["deny"] }
# Managed VM SSH (internal/organization/res_openbao_vmssh.go), for pilot
# Organizations only: the personal-key registry is a KV v2 mount
# kube-dc-ssh-keys-<org UID> whose /config the manager sets to cas_required;
# the user-certificate signer is an ssh mount kube-dc-ssh-ca-<org UID> whose
# CA the manager generates and reads (/config/ca) and whose one role it writes
# (/roles/managed-user). Signing stays with the backend's own role. A `+`
# cannot match a mount-name prefix, so the mount segment is `+`.
# OpenBao uses the single most specific match. These exact paths outrank the
# trailing globs below (+/pki_int/*, +/transit/*, +/database/roles/+), so
# those engines' paths of the same shape keep their capabilities explicitly,
# and database/config stays denied. A KV mount's bare /config (versions, CAS)
# becomes writable; the manager could already remount any of them.
path "+/+/config"                  { capabilities = ["create","read","update"] }
path "+/+/config/ca"               { capabilities = ["create","read","update"] }
path "+/+/roles/managed-user"      { capabilities = ["create","update"] }
path "+/pki_int/config"            { capabilities = ["create","read","update","delete","list"] }
path "+/pki_int/config/ca"         { capabilities = ["create","read","update","delete","list"] }
path "+/pki_int/roles/managed-user" { capabilities = ["create","read","update","delete","list"] }
# VPN access (internal/openbao/vpn_ca.go): each Organization's VPN CA is the
# pki mount kube-dc-vpn-ca in the Organization's namespace. The manager
# generates its root once, writes its two roles (device, server) and issues
# gateway server certificates from the server role. It does not use
# sign/device: the access sidecar signs device requests with its own role.
# The mount is named, not +: a + would also reach the managed SSH CA mount,
# whose roles/<name> and issue/<name> would then let the manager mint SSH
# user certificates. Its config/ca (importing a CA bundle) stays closed.
# Reading the CA (cert/ca) needs no rule: the pki engine serves cert/* to
# unauthenticated callers, so bao token capabilities reports deny there
# while the read works. Do not add a rule for it.
path "+/kube-dc-vpn-ca/root/generate/internal" { capabilities = ["create","update"] }
path "+/kube-dc-vpn-ca/roles/device"           { capabilities = ["create","update"] }
path "+/kube-dc-vpn-ca/roles/server"           { capabilities = ["create","update"] }
path "+/kube-dc-vpn-ca/issue/server"           { capabilities = ["create","update"] }
path "+/kube-dc-vpn-ca/config/ca"              { capabilities = ["deny"] }
path "+/transit/config"            { capabilities = ["create","read","update","delete","list"] }
path "+/transit/config/ca"         { capabilities = ["create","read","update","delete","list"] }
path "+/transit/roles/managed-user" { capabilities = ["create","read","update","delete","list"] }
path "+/database/config"           { capabilities = ["deny"] }
path "+/database/config/ca"        { capabilities = ["deny"] }
path "+/database/roles/managed-user" { capabilities = ["create","read","update","delete"] }
# An Organization's own system and identity backends are not engines.
path "+/sys/config"                { capabilities = ["deny"] }
path "+/sys/config/*"              { capabilities = ["deny"] }
path "+/sys/roles/*"               { capabilities = ["deny"] }
path "+/identity/config"           { capabilities = ["deny"] }
path "+/identity/config/*"         { capabilities = ["deny"] }
path "+/identity/roles/*"          { capabilities = ["deny"] }
# Exact paths outrank the trailing globs, so the VM SSH shapes are denied
# by name as well.
path "+/sys/config/ca"             { capabilities = ["deny"] }
path "+/sys/roles/managed-user"    { capabilities = ["deny"] }
path "+/identity/config/ca"        { capabilities = ["deny"] }
path "+/identity/roles/managed-user" { capabilities = ["deny"] }
# This token lives in the ROOT namespace, so every `+/+/...` rule in this
# policy also matches three- and four-segment root paths. Keep the root
# auth, system and identity configuration and roles closed:
# auth/k8s-host/config would let this token repoint TokenReview and log in as
# any k8s-host role, and auth/token/roles/* would let it define token roles.
# The first wildcard comes later than in `+/+/...`, so these outrank it; the
# names are reserved and can never be Organization namespaces.
path "auth/+/config"               { capabilities = ["deny"] }
path "auth/+/config/*"             { capabilities = ["deny"] }
path "auth/+/roles/*"              { capabilities = ["deny"] }
path "sys/+/config"                { capabilities = ["deny"] }
path "sys/+/config/*"              { capabilities = ["deny"] }
path "sys/+/roles/*"               { capabilities = ["deny"] }
path "identity/+/config"           { capabilities = ["deny"] }
path "identity/+/config/*"         { capabilities = ["deny"] }
path "identity/+/roles/*"          { capabilities = ["deny"] }
# Per-Org PKI engine (M2 Certificate Manager). EnsureOrgIntermediate
# creates the <org>/pki_int mount; EnsureProjectRole writes
# <org>/pki_int/roles/<project>; cert-manager's vault Issuer then
# signs against <org>/pki_int/sign/<project>. Glob covers every
# PKI sub-path under the per-Org mount.
path "+/sys/mounts/pki_int"     { capabilities = ["create","read","update","delete","sudo"] }
path "+/pki_int/*"              { capabilities = ["create","read","update","delete","list"] }
# Per-Org Transit engine (M3-T01 KMS). EnsureOrgTransit creates the
# <org>/transit mount; EnsureKey writes transit/keys/<name>; backend
# encrypt/decrypt hit transit/encrypt|decrypt/<name>; the controller
# rotates via transit/keys/<name>/rotate and configures
# min_decryption_version + deletion_allowed via transit/keys/<name>/config.
# `sudo` on sys/mounts/transit is required to enable the secrets
# engine (matches the pki_int path above).
path "+/sys/mounts/transit"     { capabilities = ["create","read","update","delete","sudo"] }
path "+/transit/*"              { capabilities = ["create","read","update","delete","list"] }
# Per-Org Database engine roles (M4-T02 DatabaseCredentialPolicy).
# db-manager owns the config side; the controller manager owns roles
# (static + dynamic) under <org>/database/roles/<dbname>-<rolename>.
# Mount is created by db-manager; the manager only needs role + creds.
path "+/database/roles"         { capabilities = ["list"] }
path "+/database/roles/+"       { capabilities = ["create","read","update","delete"] }
path "+/database/static-roles"  { capabilities = ["list"] }
path "+/database/static-roles/+" { capabilities = ["create","read","update","delete"] }
path "+/database/creds/+"        { capabilities = ["read"] }
path "+/database/static-creds/+" { capabilities = ["read"] }
path "+/database/rotate-role/+"  { capabilities = ["update"] }
# Identity (M2+ when external_group / group_alias are wired).
path "+/identity/group"         { capabilities = ["list"] }
path "+/identity/group/*"       { capabilities = ["create","read","update","delete","list"] }
path "+/identity/group-alias"   { capabilities = ["list"] }
path "+/identity/group-alias/*" { capabilities = ["create","read","update","delete","list"] }
# Token lookup-self (lets the manager check its own lease for renewal).
path "auth/token/lookup-self"   { capabilities = ["read"] }
path "auth/token/renew-self"    { capabilities = ["update"] }

# Managed-service database engines: Org / Project mount / provider UID name.
# The single-segment mount wildcard is necessary: Bao only accepts '*' at the
# end of a path. No tenant chooses a config or generated role name here.
path "+/+/config/kube-dc-svc-*"       { capabilities = ["create","read","update","delete"] }
path "+/+/roles/kube-dc-svc-*"        { capabilities = ["create","read","update","delete"] }
path "+/+/static-roles/kube-dc-svc-*" { capabilities = ["create","read","update","delete"] }
path "+/+/static-creds/kube-dc-svc-*" { capabilities = ["read"] }
path "+/+/rotate-role/kube-dc-svc-*"  { capabilities = ["update"] }
path "+/sys/leases/revoke-prefix/+/creds/kube-dc-svc-*" { capabilities = ["update","sudo"] }
# Only the platform controller holds these namespace-wide grants. It lists
# OpenBao's failed revocations, filters exact managed-connection lease IDs in
# code, then retries them with sync=true. Never grant revoke-force here.
path "+/sys/leases"         { capabilities = ["read","sudo"] }
path "+/sys/leases/revoke"  { capabilities = ["update"] }
