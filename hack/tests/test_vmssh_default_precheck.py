"""Unit tests for hack/vmssh-default-precheck.py (python3 -m unittest discover -s hack/tests -p 'test_vmssh*')."""
import base64
import gzip
import importlib.util
import io
import json
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "vmssh-default-precheck.py"
spec = importlib.util.spec_from_file_location("vmssh_precheck", SCRIPT)
tool = importlib.util.module_from_spec(spec)
spec.loader.exec_module(tool)

ISSUER = "https://login.example.test/realms/sso"
OIDC = ISSUER + "/protocol/openid-connect/"
BROKER_SECRET = base64.b64encode(bytes(range(32))).decode()


def sso_provider(**over):
    provider = {"alias": "sso", "providerId": "keycloak-oidc", "enabled": True, "linkOnly": False,
                "firstBrokerLoginFlowAlias": "auto-link-broker-login", "postBrokerLoginFlowAlias": "",
                "config": {"issuer": ISSUER, "authorizationUrl": OIDC + "auth?kc_idp_hint=google", "tokenUrl": OIDC + "token",
                           "jwksUrl": OIDC + "certs", "userInfoUrl": OIDC + "userinfo", "clientId": "sso-broker",
                           "validateSignature": "true", "useJwksUrl": "true", "clientSecret": "**********"}}
    provider.update(over)
    return provider


AUTO_LINK = [
    {"providerId": "idp-create-user-if-unique", "requirement": "ALTERNATIVE", "level": 0, "index": 0, "priority": 10},
    {"providerId": "idp-auto-link", "requirement": "ALTERNATIVE", "level": 0, "index": 1, "priority": 20},
]
PROFILE_MAPPERS = [{"identityProviderMapper": "oidc-user-attribute-idp-mapper", "config": {"claim": c, "user.attribute": a}}
                   for c, a in (("email", "email"), ("given_name", "firstName"))]
REALM = {"realm": "acme", "enabled": True, "bruteForceProtected": True, "permanentLockout": False, "maxSecondaryAuthFailures": 0}


class Decisions(unittest.TestCase):
    def test_secret_strength(self):
        self.assertEqual(tool.secret_strength(BROKER_SECRET), 256)
        self.assertEqual(tool.secret_strength("ab" * 32), 256)
        self.assertEqual(tool.secret_strength(base64.b64encode(bytes(16)).decode()), 128)
        self.assertLess(tool.secret_strength("hunter2"), 256)
        self.assertEqual(tool.secret_strength(""), 0)

    def test_account_policy(self):
        self.assertEqual(tool.audited_account_policy(REALM, None, [], False), [])
        self.assertEqual(tool.audited_account_policy(REALM, {"enabled": False}, [], False), [])
        for change, needle in (({"enabled": False}, "disabled"), ({"organizationsEnabled": True}, "Organizations"),
                               ({"permanentLockout": True}, "brute-force"), ({"maxSecondaryAuthFailures": 3}, "brute-force"),
                               ({"attributes": {"scimApiEnabled": "true"}}, "SCIM")):
            reasons = tool.audited_account_policy(dict(REALM, **change), None, [], False)
            self.assertTrue(any(needle in r for r in reasons), (change, reasons))
        # Lockout settings without brute-force protection are inert.
        self.assertEqual(tool.audited_account_policy(dict(REALM, bruteForceProtected=False, permanentLockout=True), None, [], False), [])
        self.assertTrue(tool.audited_account_policy(REALM, {"enabled": True}, [], False))
        self.assertTrue(tool.audited_account_policy(REALM, None, [{"id": "ldap"}], False))
        self.assertTrue(tool.audited_account_policy(REALM, None, [], True))

    def test_provider_flow_and_mappers(self):
        self.assertEqual(tool.approved_provider(sso_provider(), ISSUER), [])
        self.assertTrue(tool.approved_provider(sso_provider(postBrokerLoginFlowAlias="extra"), ISSUER))
        self.assertTrue(tool.approved_provider(sso_provider(linkOnly=True), ISSUER))
        bad = sso_provider()
        bad["config"] = dict(bad["config"], tokenUrl="https://evil.test/token", doNotStoreUsers="true")
        reasons = tool.approved_provider(bad, ISSUER)
        self.assertTrue(any("tokenUrl" in r for r in reasons) and any("transient" in r for r in reasons), reasons)

        self.assertEqual(tool.approved_login_flow("auto-link-broker-login", AUTO_LINK), [])
        nested = AUTO_LINK + [{"providerId": "x", "requirement": "REQUIRED", "level": 1}]
        self.assertEqual(tool.approved_login_flow("auto-link-broker-login", nested), [])
        disabled_extra = AUTO_LINK + [{"providerId": "x", "requirement": "DISABLED", "level": 0, "priority": 30}]
        self.assertEqual(tool.approved_login_flow("auto-link-broker-login", disabled_extra), [])
        self.assertTrue(tool.approved_login_flow("auto-link-broker-login", list(reversed([dict(e) for e in AUTO_LINK]))) == [])
        swapped = [dict(AUTO_LINK[0], priority=30), AUTO_LINK[1]]
        self.assertTrue(tool.approved_login_flow("auto-link-broker-login", swapped))
        self.assertTrue(tool.approved_login_flow("first broker login", AUTO_LINK))
        self.assertTrue(tool.approved_login_flow("auto-link-broker-login", None))

        self.assertTrue(all(tool.profile_only(m) for m in PROFILE_MAPPERS))
        self.assertFalse(tool.profile_only({"identityProviderMapper": "oidc-user-attribute-idp-mapper", "config": {"claim": "email", "user.attribute": "username"}}))
        self.assertFalse(tool.profile_only({"identityProviderMapper": "hardcoded-role-idp-mapper", "config": {}}))
        self.assertTrue(tool.preserves_subject({"protocol": "openid-connect", "protocolMapper": "oidc-usermodel-property-mapper", "config": {"claim.name": "email"}}))
        self.assertTrue(tool.preserves_subject({"protocol": "openid-connect", "protocolMapper": "oidc-full-name-mapper", "config": {}}))
        self.assertFalse(tool.preserves_subject({"protocol": "openid-connect", "protocolMapper": "oidc-usermodel-property-mapper", "config": {"claim.name": "sub"}}))
        self.assertFalse(tool.preserves_subject({"protocol": "openid-connect", "protocolMapper": "oidc-hardcoded-claim-mapper", "config": {"claim.name": "email"}}))

    def test_realm_reasons(self):
        good = tool.realm_reasons([], [sso_provider()], True, ISSUER, AUTO_LINK, PROFILE_MAPPERS, [])
        self.assertEqual(good, [])
        self.assertEqual(tool.realm_reasons([], [], False, ISSUER, None, [], []), [])
        google = {"alias": "google", "providerId": "google", "enabled": True}
        self.assertTrue(tool.realm_reasons([], [google], False, ISSUER, None, [], []))
        # A client-authentication provider is not a login provider.
        self.assertEqual(tool.realm_reasons([], [{"alias": "k8s", "providerId": "kubernetes", "enabled": True}], False, ISSUER, None, [], []), [])
        disabled = tool.realm_reasons([], [sso_provider(enabled=False)], True, ISSUER, None, [], [])
        self.assertTrue(any("disabled" in r for r in disabled), disabled)
        self.assertTrue(tool.realm_reasons([], [sso_provider(), google], True, ISSUER, AUTO_LINK, PROFILE_MAPPERS, []))
        self.assertTrue(tool.realm_reasons([], [sso_provider()], True, ISSUER, AUTO_LINK, PROFILE_MAPPERS, ["sso realm: x"]))
        self.assertTrue(tool.has_broker_provider([sso_provider(enabled=False)]))
        self.assertFalse(tool.has_broker_provider([sso_provider(providerId="oidc")]))

    def test_upstream(self):
        client = {"clientId": "sso-broker", "enabled": True, "protocol": "openid-connect",
                  "protocolMappers": [{"name": "email", "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-property-mapper", "config": {"claim.name": "email"}}]}
        google = {"alias": "google", "providerId": "google", "enabled": True}
        self.assertEqual(tool.upstream_reasons({"realm": "sso"}, [], client, [], [google], []), [])
        sub = {"name": "sub", "protocol": "openid-connect", "protocolMapper": "oidc-hardcoded-claim-mapper", "config": {"claim.name": "sub"}}
        self.assertTrue(tool.upstream_reasons({"realm": "sso"}, [], client, [sub], [google], []))
        self.assertTrue(tool.upstream_reasons({"realm": "sso"}, [], client, [], [google], [{"name": "role"}]))
        self.assertTrue(tool.upstream_reasons({"realm": "sso"}, [], None, [], [], []))
        self.assertTrue(tool.upstream_reasons(None, [], client, [], [], []))

    def test_upstream_scopes_of_any_protocol(self):
        # A SAML scope attached to sso-broker is refused, as Java refuses any
        # mapper that is not an OIDC profile claim.
        def findings(protocol):
            keycloak = FakeKeycloak({
                "/realms/sso/clients?clientId=sso-broker": [{"clientId": "sso-broker", "enabled": True, "protocol": "openid-connect",
                                                             "protocolMappers": [], "defaultClientScopes": ["extra"]}],
                "/realms/sso/client-scopes": [{"name": "extra", "protocol": protocol, "protocolMappers": [
                    {"name": "role list", "protocol": protocol, "protocolMapper": "saml-role-list-mapper"}]}],
                "/realms/sso/identity-provider/instances": [],
            })
            return tool.upstream_findings(keycloak, {"realm": "sso", "enabled": True})
        self.assertTrue(any("role list" in r for r in findings("saml")), findings("saml"))
        self.assertTrue(any("role list" in r for r in findings("openid-connect")))

    def test_broker_status_changes(self):
        has = {"a": True, "b": True, "c": False, "d": False}
        # Today: a and b enrolled, only a brokered by list; d not enrolled.
        self.assertEqual(tool.broker_status_changes({"a", "b", "c"}, {"a"}, has), [("b", False, True)])
        self.assertEqual(tool.broker_status_changes("*", "*", has), [])
        self.assertEqual(tool.broker_status_changes(None, None, has), [])
        self.assertEqual(tool.parse_realm_list(" a, b ,"), {"a", "b"})
        self.assertEqual(tool.parse_realm_list(" * "), "*")
        self.assertIsNone(tool.parse_realm_list(None))

    def test_values(self):
        merged = tool.coalesce({"a": {"b": 1, "c": 2}, "d": 3}, {"a": {"c": None, "e": 4}, "d": None})
        self.assertEqual(merged, {"a": {"b": 1, "e": 4}})
        values = {"manager": {"openBao": {"enabled": True}, "webhook": {"enabled": True}},
                  "backend": {"consoleApi": {"enabled": True}, "replicaCount": 1, "gateway": {"hostname": "b.example.test"}}}
        self.assertEqual(tool.unmet_conditions(values), [])
        self.assertEqual(len(tool.unmet_conditions({})), 4)
        scaled = tool.coalesce(values, {"backend": {"autoscaling": {"enabled": True, "maxReplicas": 1}}})
        self.assertEqual(tool.unmet_conditions(scaled), ["the backend API needs one replica without autoscaling"])
        self.assertEqual(tool.enabled_setting(values), "auto")
        self.assertEqual(tool.enabled_setting({"backend": {"vmSSH": {"enabled": False}}}), "false")

    def test_helm_record(self):
        record = {"chart": {"values": {"x": 1}}, "config": {"y": 2}}
        stored = base64.b64encode(base64.b64encode(gzip.compress(json.dumps(record).encode()))).decode()
        self.assertEqual(tool.decode_helm_release(stored), record)

    def test_operator_managed_realms(self):
        self.assertEqual(tool.operator_managed_realms({"VMSSH_OPERATOR_MANAGED_SSO_REALMS": '["a"]', "VMSSH_PILOT_ORGANIZATIONS": '["a","b"]'}), ({"a"}, True))
        self.assertEqual(tool.operator_managed_realms({"VMSSH_PILOT_ORGANIZATIONS": '["a","b"]'}), ({"a", "b"}, False))
        self.assertEqual(tool.operator_managed_realms({"VMSSH_ORGANIZATION_SCOPE": "all"}), (set(), False))
        self.assertEqual(tool.operator_managed_realms({}), (set(), False))


# ------------------------------------------------------------------ fakes


def secret(name, namespace, data, labels=None):
    return {"metadata": {"name": name, "namespace": namespace, "labels": labels or {}},
            "data": {k: base64.b64encode(v.encode()).decode() for k, v in data.items()}}


def helm_record(values):
    record = {"chart": {"values": {"backend": {"replicaCount": 1}}}, "config": values}
    stored = base64.b64encode(gzip.compress(json.dumps(record).encode())).decode()
    return {"metadata": {"name": "sh.helm.release.v1.kube-dc.v3", "labels": {"owner": "helm", "name": "kube-dc", "status": "deployed", "version": "3"}},
            "data": {"release": base64.b64encode(stored.encode()).decode()}}


GOOD_VALUES = {"manager": {"openBao": {"enabled": True}, "webhook": {"enabled": True}},
               "backend": {"consoleApi": {"enabled": True}, "gateway": {"hostname": "b.example.test"}, "vmSSH": {"operatorManagedSSORealms": None}}}


class FakeKube:
    def __init__(self, objects, lists, raw, fail=False):
        self.objects, self.lists, self.raws, self.fail = objects, lists, raw, fail

    def get(self, kind, name, namespace=None):
        if self.fail:
            raise tool.Unavailable("kubectl: connection refused")
        return self.objects.get((kind, namespace, name))

    def list(self, kind, namespace=None, selector=None):
        return self.lists.get((kind, namespace), [])

    def raw(self, path):
        if self.fail:
            raise tool.Unavailable("kubectl: connection refused")
        return self.raws.get(path)


class FakeKeycloak:
    def __init__(self, paths):
        self.paths, self.asked = paths, []

    def get(self, path):
        self.asked.append(path)
        return self.paths.get(path)


def installation(broker_secret=BROKER_SECRET, generation="7", manager_env=None, values=None, acme_providers=None,
                 keycloak_env=None, journal=True, keycloak_ns="keycloak"):
    kubevirt = {"resources": [{"name": "virtualmachines"}]}
    keycloak_env = keycloak_env if keycloak_env is not None else [
        {"name": "VMSSH_JOURNAL_EPOCH", "valueFrom": {"secretKeyRef": {"name": "kube-dc-vm-ssh-journal", "key": "epoch"}}},
        {"name": "VMSSH_JOURNAL_TOKEN", "valueFrom": {"secretKeyRef": {"name": "kube-dc-vm-ssh-journal", "key": "token"}}},
        {"name": "VMSSH_JOURNAL_REALMS", "value": "acme,beta"},
        {"name": "VMSSH_JOURNAL_BROKER_REALMS", "value": "acme"},
        {"name": "KC_FEATURES_DISABLED", "value": "workflows"}]
    objects = {
        ("service", "openbao", "openbao"): {"metadata": {"annotations": {tool.POLICY_GENERATION_ANNOTATION: generation}}},
        ("secret", "kube-dc", "master-config"): secret("master-config", "kube-dc", {
            "url": "https://login.example.test", "user": "admin", "password": "pw", "ssoEnabled": "true", "ssoBrokerSecret": broker_secret}),
        ("deployment", "kube-dc", "kube-dc-manager"): {"spec": {"template": {"spec": {"containers": [
            {"name": "manager", "env": [{"name": k, "value": v} for k, v in (manager_env or {}).items()]}]}}}},
    }
    if journal:
        objects[("secret", keycloak_ns, "kube-dc-vm-ssh-journal")] = secret("kube-dc-vm-ssh-journal", keycloak_ns,
                                                                             {"epoch": "a" * 32, "token": "b" * 64})
    lists = {
        ("secret", "kube-dc"): [helm_record(values if values is not None else GOOD_VALUES)],
        ("deployment", keycloak_ns): [{"spec": {"template": {"spec": {"containers": [{"name": "keycloak", "env": keycloak_env}]}}}}],
        ("organizations.kube-dc.com", None): [{"metadata": {"name": "acme"}}, {"metadata": {"name": "beta"}}],
    }
    paths = {
        "/serverinfo": {"features": [{"name": "WORKFLOWS", "enabled": False}]},
        "/realms": [dict(REALM), dict(REALM, realm="beta"), {"realm": "sso", "enabled": True}, {"realm": "master", "enabled": True}],
        "/realms/acme/identity-provider/instances": acme_providers if acme_providers is not None else [sso_provider()],
        "/realms/acme/authentication/flows/auto-link-broker-login/executions": AUTO_LINK,
        "/realms/acme/identity-provider/instances/sso/mappers": PROFILE_MAPPERS,
        "/realms/beta/identity-provider/instances": [],
        "/realms/sso/clients?clientId=sso-broker": [{"clientId": "sso-broker", "enabled": True, "protocol": "openid-connect", "protocolMappers": []}],
        "/realms/sso/identity-provider/instances": [{"alias": "google", "providerId": "google", "enabled": True}],
    }
    return FakeKube(objects, lists, {"/apis/kubevirt.io/v1": kubevirt}), FakeKeycloak(paths)


def run(kube, keycloak, *argv):
    out = io.StringIO()
    code = tool.main(list(argv), kube_factory=lambda *_: kube, keycloak_factory=lambda *_: keycloak, out=out)
    return code, out.getvalue()


class Report(unittest.TestCase):
    def test_ready_installation(self):
        kube, keycloak = installation()
        code, out = run(kube, keycloak)
        self.assertEqual(code, 0, out)
        self.assertIn("0 blocker(s)", out)
        self.assertTrue(all(p == "/serverinfo" or p.startswith("/realms") for p in keycloak.asked))

    def test_blockers(self):
        kube, keycloak = installation(
            broker_secret="short-secret", generation="6",
            manager_env={"VMSSH_PILOT_ORGANIZATIONS": '["acme"]'},
            values={"backend": {"vmSSH": {"operatorManagedSSORealms": None}}},
            acme_providers=[sso_provider(enabled=False)],
            keycloak_env=[{"name": "VMSSH_JOURNAL_EPOCH", "value": "e"}, {"name": "VMSSH_JOURNAL_TOKEN", "value": "t"},
                          {"name": "VMSSH_JOURNAL_REALMS", "value": "acme,beta"}, {"name": "VMSSH_JOURNAL_BROKER_REALMS", "value": "beta"},
                          {"name": "KC_FEATURES_DISABLED", "value": "workflows"}],
            journal=False)
        code, out = run(kube, keycloak)
        self.assertEqual(code, 1, out)
        for needle in ("chart", "operatorManagedSSORealms: [\"acme\"]", "--refresh-policy", "copy today's epoch",
                       "Rotate it", "the journal will refuse acme", "sso provider is disabled",
                       "beta is brokered today and not brokered under *", "acme is not brokered today and brokered under *"):
            self.assertIn(needle, out)
        self.assertNotIn("short-secret", out)

    def test_keycloak_namespace(self):
        # The journal Secret and Keycloak's env come from --keycloak-namespace.
        kube, keycloak = installation(keycloak_ns="iam")
        code, out = run(kube, keycloak, "--keycloak-namespace", "iam")
        self.assertEqual(code, 0, out)
        self.assertIn("Secret iam/kube-dc-vm-ssh-journal holds an epoch", out)
        kube, keycloak = installation(keycloak_ns="iam", keycloak_env=[], journal=False)
        code, out = run(kube, keycloak, "--keycloak-namespace", "iam")
        self.assertIn("creates Secret iam/kube-dc-vm-ssh-journal", out)
        self.assertNotIn("keycloak/kube-dc-vm-ssh-journal", out)

    def test_secrets_are_never_printed(self):
        kube, keycloak = installation(broker_secret="tiny")
        for argv in ((), ("--json",)):
            code, out = run(kube, keycloak, *argv)
            for value in ("tiny", "a" * 32, "b" * 64):
                self.assertNotIn(value, out)

    def test_json(self):
        kube, keycloak = installation(generation="")
        code, out = run(kube, keycloak, "--json")
        self.assertEqual(code, 1)
        findings = json.loads(out)
        self.assertIn({"severity": "BLOCKER", "check": "openbao policy",
                       "message": "OpenBao policy generation is absent (0); managed SSH needs 7. Run: " + tool.REFRESH_POLICY}, findings)

    def test_no_kubevirt(self):
        kube, keycloak = installation()
        kube.raws = {}
        code, out = run(kube, keycloak)
        self.assertEqual(code, 0, out)
        self.assertIn("stays off here", out)
        self.assertEqual(keycloak.asked, [])

    def test_skip_keycloak_and_unreachable(self):
        kube, keycloak = installation()
        code, out = run(kube, keycloak, "--skip-keycloak")
        self.assertEqual(code, 0, out)
        self.assertIn("skipped", out)
        self.assertEqual(keycloak.asked, [])
        kube.fail = True
        code, out = run(kube, keycloak)
        self.assertEqual(code, 2, out)
        self.assertIn("could not finish", out)


if __name__ == "__main__":
    unittest.main()
