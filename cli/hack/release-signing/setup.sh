#!/usr/bin/env bash
# One-time setup of the CLI release signing key in kube-dc/kube-dc-public.
# Needs repo ADMIN (environments and their secrets are admin-only), gh signed
# in, and Go. Run it on your own computer, not on a shared one, from a kube-dc
# checkout:
#
#   bash cli/hack/release-signing/setup.sh .
#
# What it does:
#  1. lets only repository admins create, move or delete v* tags: a run uses
#     the workflow of the tagged commit, so whoever makes the tag chooses what
#     code gets the key; and creates the environment "release": deployments
#     only from v* tags, approved by either bohdaq or voatsap;
#  2. generates a NEW ed25519 key pair in memory and stores the private half as
#     the ENVIRONMENT secret KUBE_DC_UPDATE_SIGNING_KEY. It is never written to
#     a file or printed, and GitHub does not show a secret again: that secret
#     is the only copy;
#  3. prints the PUBLIC key, for the commit that turns signing on (README.md).
#
# It refuses to replace a key that is already there: CLIs that carry the old
# public key would refuse every later release. --rotate says that is wanted.
set -euo pipefail
REPO=kube-dc/kube-dc-public
SECRET=KUBE_DC_UPDATE_SIGNING_KEY
usage="usage: $0 /path/to/kube-dc [--rotate]"
KUBE_DC=${1:?$usage}
ROTATE=${2:-}
[[ "$ROTATE" == "" || "$ROTATE" == --rotate ]] || { echo "$usage" >&2; exit 1; }
[[ -f "$KUBE_DC/cli/hack/signchecksums/main.go" ]] || { echo "no cli/hack/signchecksums in $KUBE_DC (pull main)" >&2; exit 1; }
[[ "$(gh api "repos/$REPO" --jq .permissions.admin)" == true ]] || { echo "you need admin on $REPO" >&2; exit 1; }

id() { gh api "users/$1" --jq .id; }
BOHDAQ=$(id bohdaq); VOATSAP=$(id voatsap)

# 1. v* tags: admins only (role 5).
ruleset() { gh api "repos/$REPO/rulesets" --jq '.[] | select(.name == "release tags") | .id'; }
if [[ -z "$(ruleset)" ]]; then
  gh api -X POST "repos/$REPO/rulesets" --input - >/dev/null <<'JSON'
{
  "name": "release tags",
  "target": "tag",
  "enforcement": "active",
  "conditions": { "ref_name": { "include": ["refs/tags/v*"], "exclude": [] } },
  "rules": [{ "type": "creation" }, { "type": "update" }, { "type": "deletion" }],
  "bypass_actors": [{ "actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always" }]
}
JSON
fi
# What is there now, whoever made it.
found=$(gh api "repos/$REPO/rulesets/$(ruleset)" --jq '[.target, .enforcement, (.conditions.ref_name.include | join(",")), (.conditions.ref_name.exclude | join(",")), ([.rules[].type] | sort | join(",")), ([.bypass_actors[] | "\(.actor_type) \(.actor_id)"] | join(","))] | join(";")')
[[ "$found" == "tag;active;refs/tags/v*;;creation,deletion,update;RepositoryRole 5" ]] ||
  { echo "the ruleset \"release tags\" of $REPO is not the one this script makes: $found" >&2; exit 1; }

# Either reviewer approves; the person who pushed the tag may approve it.
gh api -X PUT "repos/$REPO/environments/release" --input - >/dev/null <<JSON
{
  "wait_timer": 0,
  "prevent_self_review": false,
  "reviewers": [{ "type": "User", "id": $BOHDAQ }, { "type": "User", "id": $VOATSAP }],
  "deployment_branch_policy": { "protected_branches": false, "custom_branch_policies": true }
}
JSON
# Only tags matching v* may deploy to it (no branch at all).
policies="repos/$REPO/environments/release/deployment-branch-policies"
allowed=$(gh api "$policies" --jq '.branch_policies[] | "\(.type) \(.name)"')
if ! grep -qx 'tag v\*' <<<"$allowed"; then
  gh api -X POST "$policies" -f name='v*' -f type=tag >/dev/null
  allowed=$(gh api "$policies" --jq '.branch_policies[] | "\(.type) \(.name)"')
fi
[[ "$allowed" == 'tag v*' ]] || { printf 'the environment admits more than v* tags:\n%s\n' "$allowed" >&2; exit 1; }

# 2. A new key, straight from the generator into the secret.
present=$(gh api "repos/$REPO/environments/release/secrets" --jq '.secrets[].name')
if grep -qx "$SECRET" <<<"$present" && [[ "$ROTATE" != --rotate ]]; then
  echo "$SECRET is already set. If no CLI was released with its public key (an earlier run of this script failed, say), use --rotate; otherwise read \"Rotating\" in README.md first" >&2
  exit 1
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
(cd "$KUBE_DC/cli" && go build -o "$work/signchecksums" ./hack/signchecksums)
"$work/signchecksums" -keygen 2>"$work/public" | gh secret set "$SECRET" --env release -R "$REPO"

# 3. Only the public half is shown.
echo
echo "PUBLIC KEY, for selfupdate.PublicKey:"
cat "$work/public"
