#!/usr/bin/env python3
"""Release pre-check for managed SSH on by default.

Run it against an installation before it takes the release that turns managed
SSH on for every Organization (docs/prd/vm-ssh-on-by-default.md, sections 6
and 8). It is read-only: kubectl get, and GET requests to the Keycloak admin
API. It prints a report and exits 1 when something must be fixed first, 2
when it could not finish, 0 otherwise.

Credentials it reads, and nothing else:
  - your kubeconfig (kubectl get only);
  - Secret <namespace>/master-config: the Keycloak URL, admin user and
    password the manager logs in with, and ssoBrokerSecret, whose length and
    character set are measured, never printed;
  - Secret <keycloak namespace>/kube-dc-vm-ssh-journal: whether epoch and token have the
    generated shape (values never printed);
  - the kube-dc Helm release record (a Secret): the chart values.
The admin login (one password grant on the master realm) opens a Keycloak
session like the manager's; every other Keycloak request is a GET.

The realm audit repeats the journal provider's checks (kube-dc-ui
keycloak/vm-ssh-journal: JournalResource.auditedAccountPolicy and
BrokerAuthority.supports) on the admin API's view of each realm. Keep the two
in step when the provider changes.
"""

import argparse
import base64
import gzip
import json
import math
import re
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request

BLOCKER, WARN, INFO, OK = "BLOCKER", "WARN", "INFO", "OK"
TENANT_REALM = re.compile(r"^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
JOURNAL_EPOCH = re.compile(r"^[a-f0-9]{32}$")
JOURNAL_TOKEN = re.compile(r"^[A-Za-z0-9_-]{43,128}$")
POLICY_GENERATION_ANNOTATION = "kube-dc.com/openbao-policy-generation"
VMSSH_POLICY_GENERATION = 7  # internal/openbao.VMSSHPolicyGeneration
REFRESH_POLICY = "kube-dc bootstrap openbao setup-controller-auth <cluster> --repo <fleet-repo> --refresh-policy"
PROFILE_CLAIMS = {"email": "email", "given_name": "firstName", "family_name": "lastName"}
UPSTREAM_PROFILE_CLAIMS = {
    "name", "given_name", "family_name", "middle_name", "nickname", "preferred_username", "profile", "picture",
    "website", "email", "email_verified", "gender", "birthdate", "zoneinfo", "locale", "updated_at"}
# Identity providers that authenticate clients, not users; Keycloak's
# IdentityProviderQuery.userAuthentication() leaves them out.
CLIENT_AUTH_PROVIDERS = {"kubernetes", "spiffe"}


class Finding:
    def __init__(self, severity, check, message):
        self.severity, self.check, self.message = severity, check, message

    def as_dict(self):
        return {"severity": self.severity, "check": self.check, "message": self.message}


class Unavailable(Exception):
    """A source the report needs could not be read."""


# ---------------------------------------------------------------- decisions


def secret_strength(secret):
    """Estimated random bits of a shared secret, from its encoding.

    The CLI generates the broker secret as `openssl rand -base64 32` (256 bits).
    Hex and base64 encodings are decoded; anything else is estimated from its
    alphabet. The value never leaves this function."""
    if not secret:
        return 0
    if re.fullmatch(r"[0-9a-fA-F]+", secret) and len(secret) % 2 == 0:
        return len(secret) * 4
    if re.fullmatch(r"[A-Za-z0-9+/_-]+={0,2}", secret):
        try:
            padded = secret.replace("-", "+").replace("_", "/")
            return len(base64.b64decode(padded + "=" * (-len(padded) % 4), validate=True)) * 8
        except ValueError:
            pass
    return int(len(secret) * math.log2(94))


def unsupported_account_policy(realm):
    """JournalResource.auditedAccountPolicy minus the parts read elsewhere."""
    reasons = []
    if not realm.get("enabled", False):
        reasons.append("the realm is disabled")
    if truthy(realm.get("scimApiEnabled")) or truthy((realm.get("attributes") or {}).get("scimApiEnabled")):
        reasons.append("SCIM is enabled")
    if truthy(realm.get("organizationsEnabled")):
        reasons.append("Keycloak Organizations are enabled")
    if truthy(realm.get("bruteForceProtected")) and (
            truthy(realm.get("permanentLockout")) or int(realm.get("maxSecondaryAuthFailures") or 0) > 0):
        reasons.append("brute-force protection locks accounts permanently (permanent lockout or secondary-auth limit)")
    return reasons


def audited_account_policy(realm, delete_account, storage_providers, workflows):
    reasons = unsupported_account_policy(realm)
    if delete_account is not None and truthy(delete_account.get("enabled")):
        reasons.append("the delete_account required action is enabled")
    if storage_providers:
        reasons.append("user federation (User Storage providers) is configured")
    if workflows:
        reasons.append("the Keycloak workflows feature is on (server-wide)")
    return reasons


def user_providers(providers):
    """Java asks Keycloak for its user-authentication providers
    (IdentityProviderQuery.userAuthentication); the admin API does not say
    which those are, so this drops the client-authentication kinds it knows.
    Another client-authentication kind counts as a login provider: a false
    blocker, never a false pass."""
    return [p for p in providers if truthy(p.get("enabled")) and p.get("providerId") not in CLIENT_AUTH_PROVIDERS]


def has_broker_provider(providers):
    """Broker status under VMSSH_JOURNAL_BROKER_REALMS=*: an sso keycloak-oidc
    provider, enabled or not."""
    return any(p.get("alias") == "sso" and p.get("providerId") == "keycloak-oidc" for p in providers)


def approved_provider(provider, issuer):
    """BrokerAuthority.approvedProvider."""
    config = provider.get("config") or {}
    oidc = issuer + "/protocol/openid-connect/"
    reasons = []
    if provider.get("alias") != "sso" or provider.get("providerId") != "keycloak-oidc":
        reasons.append("the enabled login provider is %s (%s), not the platform sso broker" % (provider.get("alias"), provider.get("providerId")))
        return reasons
    if truthy(provider.get("linkOnly")):
        reasons.append("the sso provider is link-only")
    if truthy(config.get("doNotStoreUsers")):
        reasons.append("the sso provider keeps transient users")
    if truthy(config.get("filteredByClaim")):
        reasons.append("the sso provider filters by claim")
    if provider.get("postBrokerLoginFlowAlias"):
        reasons.append("the sso provider has a post-broker login flow")
    expected = {"issuer": issuer, "authorizationUrl": oidc + "auth?kc_idp_hint=google", "tokenUrl": oidc + "token",
                "jwksUrl": oidc + "certs", "userInfoUrl": oidc + "userinfo", "clientId": "sso-broker",
                "validateSignature": "true", "useJwksUrl": "true"}
    wrong = sorted(key for key, value in expected.items() if config.get(key) != value)
    if wrong:
        reasons.append("the sso provider's %s differ from the platform broker's" % ", ".join(wrong))
    return reasons


def approved_login_flow(flow_alias, executions):
    """BrokerAuthority.approvedLoginFlow on the admin API's executions list."""
    if flow_alias != "auto-link-broker-login":
        return ["the sso provider's first-broker login flow is %r, not auto-link-broker-login" % flow_alias]
    if executions is None:
        return ["the auto-link-broker-login flow is missing"]
    steps = [e for e in executions if int(e.get("level") or 0) == 0 and e.get("requirement") != "DISABLED"]
    steps.sort(key=lambda e: (e.get("priority", e.get("index", 0)), e.get("index", 0)))
    good = (len(steps) == 2
            and all(not truthy(e.get("authenticationFlow")) and not e.get("authenticationConfig")
                    and e.get("requirement") == "ALTERNATIVE" for e in steps)
            and [e.get("providerId") for e in steps] == ["idp-create-user-if-unique", "idp-auto-link"])
    return [] if good else ["the auto-link-broker-login flow is not exactly idp-create-user-if-unique then idp-auto-link, both alternative"]


def profile_only(mapper):
    if mapper.get("identityProviderMapper") != "oidc-user-attribute-idp-mapper":
        return False
    config = mapper.get("config") or {}
    allowed = PROFILE_CLAIMS.get(config.get("claim"))
    return allowed is not None and allowed == config.get("user.attribute")


def preserves_subject(mapper):
    if mapper.get("protocol") != "openid-connect":
        return False
    claim = (mapper.get("config") or {}).get("claim.name")
    kind = mapper.get("protocolMapper")
    if kind in ("oidc-usermodel-attribute-mapper", "oidc-usermodel-property-mapper"):
        return claim in UPSTREAM_PROFILE_CLAIMS
    if kind == "oidc-full-name-mapper":
        return claim in (None, "name")
    return False


def upstream_reasons(sso_realm, sso_policy_reasons, broker_client, scope_mappers, sso_providers, google_mappers):
    """The sso realm half of BrokerAuthority.supports; the same for every brokered realm."""
    if sso_realm is None:
        return ["the sso realm does not exist"]
    reasons = ["sso realm: " + r for r in sso_policy_reasons]
    if broker_client is None or not truthy(broker_client.get("enabled")) or broker_client.get("protocol") != "openid-connect":
        reasons.append("sso realm: client sso-broker is missing, disabled or not OpenID Connect")
    else:
        mappers = list(broker_client.get("protocolMappers") or []) + list(scope_mappers)
        bad = sorted({m.get("name") or m.get("protocolMapper") for m in mappers if not preserves_subject(m)})
        if bad:
            reasons.append("sso realm: client sso-broker or its scopes carry mappers that can change the subject or add claims: " + ", ".join(bad))
    for provider in user_providers(sso_providers):
        if (provider.get("alias") != "google" or provider.get("providerId") != "google"
                or provider.get("postBrokerLoginFlowAlias") or google_mappers):
            reasons.append("sso realm: login provider %s is not the plain google provider" % provider.get("alias"))
    return reasons


def realm_reasons(realm_audit, providers, brokered, issuer, flow_executions, sso_mappers, upstream):
    """Why the journal would refuse a realm under VMSSH_JOURNAL_REALMS=*."""
    reasons = list(realm_audit)
    enabled = user_providers(providers)
    if not brokered:
        if enabled:
            reasons.append("login providers without the platform sso broker: " + ", ".join(p.get("alias", "?") for p in enabled))
        return reasons
    sso = next(p for p in providers if p.get("alias") == "sso")
    if not truthy(sso.get("enabled")):
        reasons.append("the sso provider is disabled (it still counts as brokered under *): repair or remove it")
        return reasons
    if len(enabled) != 1:
        reasons.append("other login providers next to sso: " + ", ".join(p.get("alias", "?") for p in enabled if p.get("alias") != "sso"))
        return reasons
    reasons += approved_provider(sso, issuer)
    reasons += approved_login_flow(sso.get("firstBrokerLoginFlowAlias"), flow_executions)
    if not all(profile_only(m) for m in sso_mappers):
        reasons.append("the sso provider has mappers other than email, given_name and family_name to the profile")
    reasons += upstream
    return reasons


def parse_realm_list(raw):
    """VMSSH_JOURNAL_REALMS / _BROKER_REALMS: '*', a comma list, or unset (None)."""
    if raw is None:
        return None
    raw = raw.strip()
    if raw == "*":
        return "*"
    return {r.strip() for r in raw.split(",") if r.strip()}


def broker_status_changes(enrolled, brokers, has_provider_by_realm):
    """Enrolled realms whose broker status differs between today's list and *.

    A change gives the realm a new scope epoch and fences its memberships once."""
    if not enrolled:
        return []
    changes = []
    for realm, has_provider in sorted(has_provider_by_realm.items()):
        if enrolled != "*" and realm not in enrolled:
            continue
        today = has_provider if brokers == "*" else realm in (brokers or set())
        if today != has_provider:
            changes.append((realm, today, has_provider))
    return changes


def coalesce(defaults, overrides):
    """Helm's value merge: overrides win, null deletes, maps merge."""
    out = dict(defaults or {})
    for key, value in (overrides or {}).items():
        if value is None:
            out.pop(key, None)
        elif isinstance(value, dict) and isinstance(out.get(key), dict):
            out[key] = coalesce(out[key], value)
        else:
            out[key] = value
    return out


def decode_helm_release(data):
    """A Helm release record: base64 (Secret) of base64 of gzip of JSON."""
    raw = base64.b64decode(base64.b64decode(data))
    if raw[:2] == b"\x1f\x8b":
        raw = gzip.decompress(raw)
    return json.loads(raw)


def dig(values, *path, default=None):
    for key in path:
        if not isinstance(values, dict) or key not in values:
            return default
        values = values[key]
    return values


def unmet_conditions(values):
    """kube-dc.vmSSH.unmetCondition, all of them rather than the first."""
    unmet = []
    if not truthy(dig(values, "manager", "openBao", "enabled")):
        unmet.append("manager.openBao.enabled is off")
    if not truthy(dig(values, "backend", "consoleApi", "enabled")):
        unmet.append("backend.consoleApi.enabled is off")
    if not truthy(dig(values, "manager", "webhook", "enabled")):
        unmet.append("manager.webhook.enabled is off")
    autoscaling = dig(values, "backend", "autoscaling", default={}) or {}
    replicas = int(autoscaling.get("maxReplicas") or 1) if truthy(autoscaling.get("enabled")) else int(dig(values, "backend", "replicaCount", default=1) or 1)
    if truthy(autoscaling.get("enabled")) or replicas > 1:
        unmet.append("the backend API needs one replica without autoscaling")
    if not dig(values, "backend", "gateway", "hostname"):
        unmet.append("backend.gateway.hostname is empty")
    return unmet


def enabled_setting(values):
    raw = dig(values, "backend", "vmSSH", "enabled")
    return "auto" if raw is None or str(raw) in ("", "auto") else str(raw).lower()


def operator_managed_realms(manager_env):
    """The realms whose sso provider the manager leaves to the operator today:
    VMSSH_OPERATOR_MANAGED_SSO_REALMS, else the pilot list (res_keycloak_sso_idp.go)."""
    if "VMSSH_OPERATOR_MANAGED_SSO_REALMS" in manager_env:
        return set(json.loads(manager_env["VMSSH_OPERATOR_MANAGED_SSO_REALMS"] or "[]")), True
    for key in ("VMSSH_ORGANIZATION_SCOPE", "VMSSH_PILOT_ORGANIZATIONS"):
        raw = (manager_env.get(key) or "").strip()
        if raw and raw != "all":
            return set(json.loads(raw)), False
    return set(), False


def truthy(value):
    return value is True or (isinstance(value, str) and value.lower() == "true")


# ---------------------------------------------------------------- sources


class Kube:
    def __init__(self, kubeconfig=None, context=None, run=subprocess.run):
        self.base = ["kubectl"] + (["--kubeconfig", kubeconfig] if kubeconfig else []) + (["--context", context] if context else [])
        self.run = run

    def _json(self, args):
        p = self.run(self.base + args, capture_output=True, text=True)
        if p.returncode != 0:
            if "NotFound" in p.stderr or "not found" in p.stderr:
                return None
            raise Unavailable("kubectl %s: %s" % (" ".join(args), p.stderr.strip()[:300]))
        return json.loads(p.stdout)

    def get(self, kind, name, namespace=None):
        return self._json(["get", kind, name, "-o", "json"] + (["-n", namespace] if namespace else []))

    def list(self, kind, namespace=None, selector=None):
        args = ["get", kind, "-o", "json"] + (["-n", namespace] if namespace else ["-A"])
        if selector:
            args += ["-l", selector]
        out = self._json(args)
        return [] if out is None else out.get("items", [])

    def raw(self, path):
        return self._json(["get", "--raw", path])


class Keycloak:
    def __init__(self, url, user, password, opener=urllib.request.urlopen):
        self.url, self.opener = url.rstrip("/"), opener
        body = urllib.parse.urlencode({"grant_type": "password", "client_id": "admin-cli", "username": user, "password": password}).encode()
        try:
            with self.opener(urllib.request.Request(self.url + "/realms/master/protocol/openid-connect/token", data=body), timeout=15) as r:
                self.token = json.loads(r.read())["access_token"]
        except (urllib.error.URLError, KeyError, ValueError) as e:
            raise Unavailable("Keycloak admin login at %s failed: %s" % (self.url, getattr(e, "reason", e)))

    def get(self, path):
        request = urllib.request.Request(self.url + "/admin" + path, headers={"Authorization": "Bearer " + self.token, "Accept": "application/json"})
        try:
            with self.opener(request, timeout=15) as r:
                return json.loads(r.read())
        except urllib.error.HTTPError as e:
            if e.code == 404:
                return None
            raise Unavailable("Keycloak GET %s: HTTP %d" % (path, e.code))
        except urllib.error.URLError as e:
            raise Unavailable("Keycloak GET %s: %s" % (path, e.reason))


def container_env(workload, container=None):
    """Literal env of a workload's container, and valueFrom refs by name."""
    for c in dig(workload, "spec", "template", "spec", "containers", default=[]) or []:
        if container is None or c.get("name") == container:
            literal = {e["name"]: e.get("value", "") for e in c.get("env") or [] if "valueFrom" not in e}
            refs = {e["name"]: e["valueFrom"] for e in c.get("env") or [] if "valueFrom" in e}
            return literal, refs
    return {}, {}


def secret_data(secret):
    return {k: base64.b64decode(v).decode("utf-8", "replace") for k, v in ((secret or {}).get("data") or {}).items()}


# ---------------------------------------------------------------- the check


def run_checks(kube, keycloak_factory, args):
    findings = []
    add = lambda severity, check, message: findings.append(Finding(severity, check, message))

    # KubeVirt (D7): without it managed SSH stays off and nothing else matters.
    vms = kube.raw("/apis/kubevirt.io/v1")
    served = vms is not None and any(r.get("name") == "virtualmachines" for r in vms.get("resources", []))
    if not served:
        add(INFO, "kubevirt", "kubevirt.io/v1 virtualmachines is not served: managed SSH stays off here (D7); nothing to prepare.")
        return findings
    add(OK, "kubevirt", "kubevirt.io/v1 virtualmachines is served.")

    # Chart values and the auto-enable conditions.
    records = kube.list("secret", args.namespace, "owner=helm,name=%s,status=deployed" % args.release)
    if not records:
        raise Unavailable("no deployed Helm release %s in %s" % (args.release, args.namespace))
    record = decode_helm_release(max(records, key=lambda s: int(dig(s, "metadata", "labels", "version", default="0")))["data"]["release"])
    values = coalesce(dig(record, "chart", "values", default={}), record.get("config") or {})
    setting = enabled_setting(values)
    unmet = unmet_conditions(values)
    if setting == "false":
        add(WARN, "chart", "backend.vmSSH.enabled is false: managed SSH stays off. Unset it to take the default.")
    elif unmet:
        add(BLOCKER, "chart", "managed SSH would stay off (auto) or fail the render (true): " + "; ".join(unmet)
            + ". Fix these values (the Fleet base turns the Console API on at the release unless this cluster sets it).")
    else:
        add(OK, "chart", "OpenBao, Console API, manager webhook, one backend replica and the backend hostname are set.")

    # Operator-managed SSO realms.
    manager = kube.get("deployment", args.manager_deployment, args.namespace)
    manager_env, _ = container_env(manager, "manager") if manager else ({}, {})
    managed, explicit = operator_managed_realms(manager_env)
    declared = dig(values, "backend", "vmSSH", "operatorManagedSSORealms")
    if managed and not explicit and declared is None:
        add(BLOCKER, "operator-managed realms", "the manager leaves the sso provider of %s to the operator today only because they are pilots. "
            "Set backend.vmSSH.operatorManagedSSORealms: %s before the release, or the manager starts managing it."
            % (", ".join(sorted(managed)), json.dumps(sorted(managed))))
    elif managed:
        add(INFO, "operator-managed realms", "backend.vmSSH.operatorManagedSSORealms keeps %s under operator control." % ", ".join(sorted(managed)))
    else:
        add(OK, "operator-managed realms", "no realm's sso provider is operator-managed today.")

    # OpenBao policy generation.
    svc = kube.get("service", "openbao", "openbao")
    if svc is None:
        add(WARN, "openbao policy", "svc/openbao not found in namespace openbao: the generation cannot be read and gates nothing.")
    else:
        raw = (dig(svc, "metadata", "annotations", default={}) or {}).get(POLICY_GENERATION_ANNOTATION, "")
        generation = int(raw) if raw.strip().isdigit() else 0
        if generation < VMSSH_POLICY_GENERATION:
            add(BLOCKER, "openbao policy", "OpenBao policy generation is %s; managed SSH needs %d. Run: %s"
                % (raw or "absent (0)", VMSSH_POLICY_GENERATION, REFRESH_POLICY))
        else:
            add(OK, "openbao policy", "OpenBao policy generation %d." % generation)

    # The journal identity and today's journal configuration.
    keycloak_workload = next((w for kind in ("deployment", "statefulset") for w in kube.list(kind, args.keycloak_namespace)
                              if container_env(w, "keycloak")[0] or container_env(w, "keycloak")[1]), None)
    kc_env, kc_refs = container_env(keycloak_workload, "keycloak") if keycloak_workload else ({}, {})
    journal_on = any(name in kc_env or name in kc_refs for name in ("VMSSH_JOURNAL_EPOCH", "VMSSH_JOURNAL_TOKEN"))
    journal_ref = args.keycloak_namespace + "/kube-dc-vm-ssh-journal"
    journal = secret_data(kube.get("secret", "kube-dc-vm-ssh-journal", args.keycloak_namespace))
    shape_ok = bool(JOURNAL_EPOCH.match(journal.get("epoch", ""))) and bool(JOURNAL_TOKEN.match(journal.get("token", "")))
    from_secret = all(dig(kc_refs.get(n), "secretKeyRef", "name") == "kube-dc-vm-ssh-journal" for n in ("VMSSH_JOURNAL_EPOCH", "VMSSH_JOURNAL_TOKEN"))
    if journal and not shape_ok:
        add(BLOCKER, "journal identity", "Secret %s exists but epoch is not 32 lowercase hex digits or token is not 43-128 base64url characters." % journal_ref)
    elif journal and journal_on and not from_secret:
        add(WARN, "journal identity", "Secret %s exists, Keycloak still reads its journal env elsewhere: check the Secret holds the same epoch and token before the Fleet switch (section 8, step 2)." % journal_ref)
    elif journal:
        add(OK, "journal identity", "Secret %s holds an epoch and a token of the generated shape." % journal_ref)
    elif journal_on:
        add(BLOCKER, "journal identity", "Keycloak runs a journal but Secret %s is missing: copy today's epoch and token into it first (section 8, step 1). A new identity would fence every membership." % journal_ref)
    else:
        add(INFO, "journal identity", "no journal today; the vmssh-journal-identity Job creates Secret %s at the release." % journal_ref)
    if any(name in kc_refs and name not in ("VMSSH_JOURNAL_EPOCH", "VMSSH_JOURNAL_TOKEN") for name in ("VMSSH_JOURNAL_REALMS", "VMSSH_JOURNAL_BROKER_REALMS")):
        add(WARN, "journal config", "VMSSH_JOURNAL_REALMS or VMSSH_JOURNAL_BROKER_REALMS comes from a reference; broker-status changes are judged as if unset.")
    enrolled = parse_realm_list(kc_env.get("VMSSH_JOURNAL_REALMS"))
    brokers = parse_realm_list(kc_env.get("VMSSH_JOURNAL_BROKER_REALMS"))

    # Master config: the broker secret and the Keycloak login.
    config = secret_data(kube.get("secret", args.config_secret, args.namespace))
    if not config:
        raise Unavailable("Secret %s/%s not found" % (args.namespace, args.config_secret))
    sso_on = str(config.get("ssoEnabled", "")).lower() == "true"
    bits = secret_strength(config.get("ssoBrokerSecret", ""))
    if sso_on and bits < 256:
        add(BLOCKER, "broker secret", "ssoBrokerSecret carries about %d random bits (%d characters); it must be at least 32 random bytes because realm administrators can read its SHA-256. Rotate it (openssl rand -base64 32)." % (bits, len(config.get("ssoBrokerSecret", ""))))
    elif sso_on:
        add(OK, "broker secret", "ssoBrokerSecret carries at least 256 random bits by its encoding.")
    else:
        add(INFO, "broker secret", "SSO brokering is off (ssoEnabled is not true).")

    # Realms the journal audit would refuse under *, and broker status changes.
    if args.skip_keycloak:
        add(WARN, "realm audit", "skipped (--skip-keycloak): realms the journal would refuse are not listed.")
        return findings
    keycloak = keycloak_factory(args.keycloak_url or config.get("url", ""), config.get("user", ""), config.get("password", ""))
    issuer = kc_env.get("VMSSH_JOURNAL_BROKER_ISSUER") or (args.keycloak_issuer or config.get("url", "").rstrip("/")) + "/realms/sso"
    features = dig(keycloak.get("/serverinfo") or {}, "features", default=None)
    workflows = None
    if isinstance(features, list):
        workflows = any(f.get("name", "").upper() == "WORKFLOWS" and truthy(f.get("enabled")) for f in features)
    elif "workflows" in kc_env.get("KC_FEATURES_DISABLED", ""):
        workflows = False
    if workflows:
        add(BLOCKER, "keycloak workflows", "the Keycloak workflows feature is on: the journal refuses every realm. Set KC_FEATURES_DISABLED=workflows.")
    elif workflows is None:
        add(WARN, "keycloak workflows", "could not tell whether the Keycloak workflows feature is on (server info lists no features).")

    realms = {r["realm"]: r for r in keycloak.get("/realms") or []}
    orgs = sorted({o["metadata"]["name"] for o in kube.list("organizations.kube-dc.com")})
    providers = {}
    for org in orgs:
        if org not in realms:
            add(WARN, "realm audit", "Organization %s has no Keycloak realm." % org)
            continue
        providers[org] = keycloak.get("/realms/%s/identity-provider/instances" % urllib.parse.quote(org)) or []
    has_provider = {org: has_broker_provider(p) for org, p in providers.items()}
    # The sso realm half of the audit is the same for every brokered realm.
    upstream = upstream_findings(keycloak, realms.get("sso")) if any(has_provider.values()) else []
    refused = {}
    for org, realm_providers in providers.items():
        q = urllib.parse.quote(org)
        audit = audited_account_policy(realms[org], keycloak.get("/realms/%s/authentication/required-actions/delete_account" % q),
                                       keycloak.get("/realms/%s/components?type=org.keycloak.storage.UserStorageProvider" % q) or [], False)
        executions, mappers = None, []
        sso = next((p for p in realm_providers if p.get("alias") == "sso"), None)
        if has_provider[org] and sso is not None and truthy(sso.get("enabled")):
            alias = sso.get("firstBrokerLoginFlowAlias") or ""
            executions = keycloak.get("/realms/%s/authentication/flows/%s/executions" % (q, urllib.parse.quote(alias))) if alias else None
            mappers = keycloak.get("/realms/%s/identity-provider/instances/sso/mappers" % q) or []
        reasons = realm_reasons(audit, realm_providers, has_provider[org], issuer, executions, mappers, upstream)
        if reasons:
            refused[org] = reasons
    for org, reasons in sorted(refused.items()):
        add(BLOCKER, "realm audit", "the journal will refuse %s, so managed SSH there fails closed: %s." % (org, "; ".join(reasons)))
    if not refused:
        add(OK, "realm audit", "the journal audit accepts all %d Organization realms." % len(has_provider))
    extra = sorted(r for r in realms if r not in orgs and r not in ("master", "sso") and TENANT_REALM.match(r))
    if extra:
        add(INFO, "realm audit", "realms without an Organization that * also enrolls (journal write guards apply): " + ", ".join(extra))
    for realm, today, under_all in broker_status_changes(enrolled, brokers, has_provider):
        add(WARN, "broker status", "%s is %s today and %s under *: its scope epoch changes, so its managed SSH memberships are fenced once at the switch and recover from a fresh observation. Accept that, or keep VMSSH_JOURNAL_BROKER_REALMS a list until the realm's sso provider matches it."
            % (realm, "brokered" if today else "not brokered", "brokered" if under_all else "not brokered"))
    return findings


def upstream_findings(keycloak, sso_realm):
    if sso_realm is None:
        return ["the sso realm does not exist"]
    policy = audited_account_policy(sso_realm, keycloak.get("/realms/sso/authentication/required-actions/delete_account"),
                                    keycloak.get("/realms/sso/components?type=org.keycloak.storage.UserStorageProvider") or [], False)
    clients = keycloak.get("/realms/sso/clients?clientId=sso-broker") or []
    client = next((c for c in clients if c.get("clientId") == "sso-broker"), None)
    scope_mappers = []
    if client is not None:
        attached = set(client.get("defaultClientScopes") or []) | set(client.get("optionalClientScopes") or [])
        for scope in keycloak.get("/realms/sso/client-scopes") or []:
            # Every attached scope, whatever its protocol: preserves_subject
            # refuses a mapper of another protocol, as Java does for any
            # mapper it is shown. A non-OIDC scope on sso-broker is a
            # mistake either way, so refusing it costs nothing.
            if scope.get("name") in attached:
                scope_mappers += scope.get("protocolMappers") or []
    providers = keycloak.get("/realms/sso/identity-provider/instances") or []
    google_mappers = keycloak.get("/realms/sso/identity-provider/instances/google/mappers") or [] if any(p.get("alias") == "google" for p in providers) else []
    return upstream_reasons(sso_realm, policy, client, scope_mappers, providers, google_mappers)


def report(findings, out=sys.stdout):
    order = {BLOCKER: 0, WARN: 1, INFO: 2, OK: 3}
    for f in sorted(findings, key=lambda f: order[f.severity]):
        print("%-7s %-24s %s" % (f.severity, f.check, f.message), file=out)
    blockers = sum(f.severity == BLOCKER for f in findings)
    print("\n%d blocker(s). %s" % (blockers, "Fix them before the release." if blockers else "Nothing blocks the release."), file=out)
    return 1 if blockers else 0


def main(argv=None, kube_factory=Kube, keycloak_factory=Keycloak, out=sys.stdout):
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("--kubeconfig")
    parser.add_argument("--context")
    parser.add_argument("--namespace", default="kube-dc", help="kube-dc namespace (master-config, Helm release, manager)")
    parser.add_argument("--release", default="kube-dc", help="Helm release name")
    parser.add_argument("--config-secret", default="master-config")
    parser.add_argument("--manager-deployment", default="kube-dc-manager")
    parser.add_argument("--keycloak-namespace", default="keycloak")
    parser.add_argument("--keycloak-url", help="reach Keycloak here instead of master-config's url (e.g. a port-forward)")
    parser.add_argument("--keycloak-issuer", help="public Keycloak origin for the broker issuer when --keycloak-url is a port-forward")
    parser.add_argument("--skip-keycloak", action="store_true", help="skip the realm audit")
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    try:
        findings = run_checks(kube_factory(args.kubeconfig, args.context), keycloak_factory, args)
    except Unavailable as e:
        print("could not finish: %s" % e, file=out)
        return 2
    if args.json:
        json.dump([f.as_dict() for f in findings], out, indent=2)
        out.write("\n")
        return 1 if any(f.severity == BLOCKER for f in findings) else 0
    return report(findings, out)


if __name__ == "__main__":
    sys.exit(main())
