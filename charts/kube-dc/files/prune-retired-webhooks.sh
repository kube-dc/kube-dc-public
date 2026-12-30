#!/bin/sh
set -eu

# cainjector can own caBundle even after the Helm-owned webhook is retired.
# Remove only names owned by Helm that the target chart stopped rendering.
prune_config() {
  resource=$1
  name=$2
  desired=$3
  for attempt in 1 2 3; do
    live=$(kubectl get "$resource" "$name" --ignore-not-found --show-managed-fields -o json)
    [ -n "$live" ] || return 0
    patch=$(printf '%s\n' "$live" | jq -ce --arg release "$HELM_RELEASE" \
      --arg namespace "$HELM_NAMESPACE" --argjson desired "$desired" '
      if .metadata.annotations["meta.helm.sh/release-name"] != $release or
         .metadata.annotations["meta.helm.sh/release-namespace"] != $namespace then
        error("webhook configuration belongs to a different release")
      else
        [ .metadata.managedFields[]?
          | select(.manager == "helm" or .manager == "helm-controller")
          | .fieldsV1["f:webhooks"] // {} | keys[] | select(startswith("k:"))
          | ltrimstr("k:") | fromjson | .name ] as $owned
        | [.webhooks | to_entries[] | .value.name as $name
          | select(($owned | index($name)) != null and ($desired | index($name)) == null)
          | .key] as $retired
        | if ($retired | length) == 0 then [] else
            [{op: "test", path: "/metadata/resourceVersion", value: .metadata.resourceVersion}]
            + [$retired | reverse[] | {op: "remove", path: "/webhooks/\(.)"}]
          end
      end')
    [ "$patch" != '[]' ] || return 0
    if kubectl patch "$resource" "$name" --type=json --patch "$patch"; then
      return 0
    fi
    sleep "$attempt"
  done
  return 1
}

configs=$(printf '%s\n' "$DESIRED_WEBHOOKS" | jq -ce 'if type == "array" then . else error("expected a list of webhook configurations") end')
for config in $(printf '%s\n' "$configs" | jq -c '.[]'); do
  resource=$(printf '%s\n' "$config" | jq -er '.resource')
  name=$(printf '%s\n' "$config" | jq -er '.name')
  desired=$(printf '%s\n' "$config" | jq -ce '.webhooks')
  prune_config "$resource" "$name" "$desired"
done
