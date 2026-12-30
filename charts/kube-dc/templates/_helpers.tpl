{{- define "kube-dc.frontend.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 54 | trimSuffix "-" }}-frontend
{{- end }}

{{- define "kube-dc.backend.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 55 | trimSuffix "-" }}-backend
{{- end }}

{{- define "kube-dc.manager.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 55 | trimSuffix "-" }}-manager
{{- end }}

{{- define "kube-dc.frontend.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 54 | trimSuffix "-" }}-frontend
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 54 | trimSuffix "-" }}-frontend
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 54 | trimSuffix "-" }}-frontend
{{- end }}
{{- end }}
{{- end }}

{{- define "kube-dc.backend.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 54 | trimSuffix "-" }}-backend
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 54 | trimSuffix "-" }}-backend
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 54 | trimSuffix "-" }}-backend
{{- end }}
{{- end }}
{{- end }}

{{- define "kube-dc.manager.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 54 | trimSuffix "-" }}-manager
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 54 | trimSuffix "-" }}-manager
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 54 | trimSuffix "-" }}-manager
{{- end }}
{{- end }}
{{- end }}

{{- define "kube-dc.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}


{{- define "kube-dc.frontend.labels" -}}
helm.sh/chart: {{ include "kube-dc.chart" . }}
{{ include "kube-dc.frontend.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "kube-dc.manager.labels" -}}
helm.sh/chart: {{ include "kube-dc.chart" . }}
{{ include "kube-dc.manager.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}


{{- define "kube-dc.backend.labels" -}}
helm.sh/chart: {{ include "kube-dc.chart" . }}
{{ include "kube-dc.backend.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "kube-dc.frontend.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kube-dc.frontend.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "kube-dc.manager.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kube-dc.manager.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "kube-dc.backend.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kube-dc.backend.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- /* The backend worker Deployment's pods. Their name differs from the API's
so the backend Service (and anything else selecting the API pods) never
matches them. */}}
{{- define "kube-dc.backend.worker.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kube-dc.backend.name" . }}-worker
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: worker
{{- end }}

{{- /* The dedicated Grafana UID replica (more than one API replica): its name
differs from the API's, so the backend Service never selects it. */}}
{{- define "kube-dc.backend.grafana.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kube-dc.backend.name" . }}-grafana
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: grafana
{{- end }}

{{- define "kube-dc.backend.grafana.labels" -}}
helm.sh/chart: {{ include "kube-dc.chart" . }}
{{ include "kube-dc.backend.grafana.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- /* True when the API scales and something must run in one copy: the
Grafana UID launch, login check and query proxy (their grants live in one
process), and backend.dedicatedReplica.paths with their volumes
(docs/internal/multi-replica-api.md). The replica is kube-dc-backend-grafana. */}}
{{- /* The hosted MCP endpoint's base URL (docs/prd/hosted-mcp.md); each
organization is <url>/<org>. */}}
{{- define "kube-dc.mcp.publicURL" -}}
{{- $mcp := .Values.backend.mcp | default dict -}}
{{- $mcp.publicURL | default (printf "https://%s/mcp" .Values.backend.gateway.hostname) -}}
{{- end }}

{{- define "kube-dc.backend.grafanaDedicated" -}}
{{- $api := ternary (int .Values.backend.autoscaling.maxReplicas) (int .Values.backend.replicaCount) (.Values.backend.autoscaling.enabled | default false) -}}
{{- if and (or .Values.observabilityUID.grafanaEnabled ((.Values.backend.dedicatedReplica | default dict).paths)) (gt $api 1) }}true{{ end -}}
{{- end }}

{{- define "kube-dc.backend.worker.labels" -}}
helm.sh/chart: {{ include "kube-dc.chart" . }}
{{ include "kube-dc.backend.worker.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "kube-dc.frontend.serviceAccountName" -}}
{{- default (include "kube-dc.frontend.fullname" .) .Values.frontend.serviceAccount.name }}
{{- end }}

{{- define "kube-dc.backend.serviceAccountName" -}}
{{- default (include "kube-dc.backend.fullname" .) .Values.backend.serviceAccount.name }}
{{- end }}

{{- define "kube-dc.manager.serviceAccountName" -}}
{{- default (include "kube-dc.manager.fullname" .) .Values.manager.serviceAccount.name }}
{{- end }}

{{- define "kube-dc.k8manager.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 52 | trimSuffix "-" }}-k8-manager
{{- end }}

{{- define "kube-dc.k8manager.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 52 | trimSuffix "-" }}-k8-manager
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 52 | trimSuffix "-" }}-k8-manager
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 52 | trimSuffix "-" }}-k8-manager
{{- end }}
{{- end }}
{{- end }}

{{- define "kube-dc.k8manager.labels" -}}
helm.sh/chart: {{ include "kube-dc.chart" . }}
{{ include "kube-dc.k8manager.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "kube-dc.k8manager.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kube-dc.k8manager.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "kube-dc.dbmanager.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 52 | trimSuffix "-" }}-db-manager
{{- end }}

{{- define "kube-dc.dbmanager.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 52 | trimSuffix "-" }}-db-manager
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 52 | trimSuffix "-" }}-db-manager
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 52 | trimSuffix "-" }}-db-manager
{{- end }}
{{- end }}
{{- end }}

{{- define "kube-dc.dbmanager.labels" -}}
helm.sh/chart: {{ include "kube-dc.chart" . }}
{{ include "kube-dc.dbmanager.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "kube-dc.dbmanager.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kube-dc.dbmanager.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}


{{/*
Effective URL for a single OS-image catalog entry.

Inputs:
  .entry - one catalog entry from .Values.osImages.catalog
  .root  - the chart context ($), so we can read .root.Values.osImages.mirrorBaseURL

If a cluster-level mirror is configured (`osImages.mirrorBaseURL` is
non-empty) AND the entry has a `mirrorPath`, render the URL as
`<mirrorBaseURL>/<mirrorPath>` with one slash between. Otherwise fall
back to the entry's `upstreamURL`.
*/}}
{{- define "kube-dc.osImageURL" -}}
{{- $mirror := default "" .root.Values.osImages.mirrorBaseURL -}}
{{- if and $mirror .entry.mirrorPath -}}
{{ printf "%s/%s" (trimSuffix "/" $mirror) (trimPrefix "/" .entry.mirrorPath) }}
{{- else -}}
{{ .entry.upstreamURL }}
{{- end -}}
{{- end -}}

{{- /*
Pod-template labels. Deliberately NOT the full <component>.labels set:
helm.sh/chart embeds the chart VERSION, so putting it on pod templates
forces a rollout of every Deployment on every chart-only version bump
(no image/config change). Pod templates get the selectorLabels plus the
appVersion (which only moves when the shipped images move — a roll is
then correct). helm.sh/chart + managed-by stay on object metadata.
*/}}
{{- define "kube-dc.podVersionLabel" -}}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
{{- end }}


{{/*
Resolve the management-cluster API endpoint consumed by an infra-side
component. The second argument is that component's legacy value so an empty
mode remains upgrade-neutral. Explicit modes form the new fleet contract.
*/}}
{{- define "kube-dc.managementAPIEndpoint" -}}
{{- $root := index . 0 -}}
{{- $legacy := index . 1 -}}
{{- $mode := default "" $root.Values.managementAPI.mode -}}
{{- if eq $mode "" -}}
{{- $legacy -}}
{{- else if eq $mode "external" -}}
{{- required "managementAPI.externalEndpoint or kubeApiExternalUrl is required in external mode" (default $root.Values.kubeApiExternalUrl $root.Values.managementAPI.externalEndpoint) -}}
{{- else if eq $mode "platformVIP" -}}
{{- /*
  RETIRED 2026-08-07 (front-door simplification, docs/prd/
  front-door-simplification-implementation.md §1.1). This mode meant "dial the
  Fork-E kube-api MetalLB VIP:6443". No cluster ever used it, and `service`
  mode reaches the apiserver's own ClusterIP over the dual-home infra NIC —
  no VIP, no hairpin, one fewer moving part. Fail loudly rather than silently
  resolving something else: an operator who set this expects a specific
  datapath.
*/ -}}
{{- fail "managementAPI.mode=platformVIP is RETIRED. Use mode=service (reaches the apiserver ClusterIP over the dual-home infra NIC; requires manager.infraAttachment.enabled=true, managementAPI.serviceIP and .serviceCIDR) or mode=external (public kube-api hostname). See docs/prd/front-door-simplification-implementation.md" -}}
{{- else if eq $mode "service" -}}
{{- if not $root.Values.manager.infraAttachment.enabled -}}
{{- fail "managementAPI.mode=service requires manager.infraAttachment.enabled=true" -}}
{{- end -}}
{{- $serviceIP := required "managementAPI.serviceIP is required in service mode" $root.Values.managementAPI.serviceIP -}}
{{- $serviceCIDR := required "managementAPI.serviceCIDR is required in service mode" $root.Values.managementAPI.serviceCIDR -}}
{{- else -}}
{{- fail (printf "managementAPI.mode must be external or service; got %q (platformVIP is retired)" $mode) -}}
{{- end -}}
{{- end -}}

{{/*
Fail-closed manager admission includes project and routed networks, managed
service protection, FIP source policy and selected DNS deployments. Keep
the budget, replica floor and node spread together. They were previously derived from
different subsets of them, so a managed-services-only installation got the
budget but neither a replica floor nor a spread, and both manager replicas
could land on one node while ordinary tenant Pod/PVC/Secret admission depended
on them (release-boundary review 2026-09-05, F3).
*/}}
{{- define "kube-dc.manager.failClosedAdmission" -}}
{{- if and .Values.manager.webhook.enabled (or .Values.projectNetwork.enabled .Values.routedNetwork.enabled .Values.projectPolicies.protectManagedServices.enabled .Values.manager.fipSourcePolicy.enabled .Values.tenantPortSecurity.dnsProjects .Values.tenantPortSecurity.dnsAllProjects) -}}
true
{{- end -}}
{{- end }}

{{/*
kube-dc.manager.highlyAvailableAdmission — fail-closed admission AND the
replicas to serve it. The HA machinery (topology spread with minDomains: 2, a
PodDisruptionBudget) is derived from this, never from the fail-closed flag
alone: on a knowingly single-replica installation minDomains: 2 makes a
rolling update's surge pod unschedulable (fewer eligible domains than
minDomains puts the global minimum at zero, so the new pod is skew 2) and the
rollout stalls forever, while the budget blocks the drain the operator already
accepted. Round 81.
*/}}
{{- define "kube-dc.manager.highlyAvailableAdmission" -}}
{{- if and (include "kube-dc.manager.failClosedAdmission" .) (ge (int .Values.manager.replicaCount) 2) -}}
true
{{- end -}}
{{- end }}

{{/*
kube-dc.reservedLabelKeysCEL — the CEL list literal of every label key a tenant
identity may not set: the platform's own markers, the built-in families'
selector keys (CNPG, MariaDB, and Strimzi's, reserved since before the
registry existed), and every selector key of a family added in
.Values.serviceFamilies.extra. One definition, used by all three policies, so
adding a family reserves its keys everywhere at once.
*/}}
{{- define "kube-dc.reservedLabelKeysCEL" -}}
{{- include "kube-dc.serviceFamilies.validate" . -}}
{{- $keys := list "services.kube-dc.com/managed-by" "services.kube-dc.com/instance-uid" "services.kube-dc.com/instance" "services.kube-dc.com/provenance" "kube-dc.com/managed-db" "cnpg.io/cluster" "cnpg.io/poolerName" "strimzi.io/cluster" -}}
{{- range .Values.serviceFamilies.extra }}
{{- range .selectorKeys }}
{{- if not (has . $keys) }}{{ $keys = append $keys . }}{{ end }}
{{- end }}
{{- end -}}
"[{{ range $i, $k := $keys }}{{ if $i }}, {{ end }}'{{ $k }}'{{ end }}]"
{{- end }}

{{- /*
kube-dc.identity.trustedEdge -- the CEL predicate over one ownerReference `o`
that the owner-forgery policy treats as a TRUSTED edge; the one definition
behind variables.ownerTrusted (exists) and every operator carve-out (all).
Two arms. The platform's own kinds and the kube-system workload kinds --
including every registered family's via kinds in core/apps/batch -- are
trusted through CONTROLLER references only (metav1.GetControllerOf; a
tenant's non-controller garbage-collection reference to their own
Deployment is theirs). The engine kinds -- CNPG Cluster, MariaDB, every
registered family's roots and its custom via kinds -- are trusted through
ANY reference: Strimzi owns its pod set through a non-controller reference
to the KafkaNodePool, the classifier follows that edge for custom kinds, and
a tenant has no business referencing a platform engine as an owner at all.
*/}}
{{- define "kube-dc.identity.trustedEdge" -}}
(o.?controller.orValue(false) && (
          (o.apiVersion == 'apps/v1' && o.kind in ['Deployment', 'ReplicaSet', 'StatefulSet'])
          || (o.apiVersion == 'batch/v1' && o.kind in ['Job', 'CronJob'])
          || (o.apiVersion == 'kamaji.clastix.io/v1alpha1' && o.kind == 'TenantControlPlane')
          || (o.apiVersion == 'k8s.kube-dc.com/v1alpha1' && o.kind in ['KdcCluster', 'KdcClusterDatastore'])
          || (o.apiVersion == 'db.kube-dc.com/v1alpha1' && o.kind == 'KdcDatabase')
{{- range .Values.serviceFamilies.extra }}{{ range .engineRoots }}{{ range .via }}{{ if has (.group | default "") (list "" "apps" "batch") }}
          || (o.apiVersion == '{{ if .group }}{{ .group }}/{{ end }}{{ .version }}' && o.kind == '{{ .kind }}')
{{- end }}{{ end }}{{ end }}{{ end }}))
          || (o.apiVersion == 'postgresql.cnpg.io/v1' && o.kind == 'Cluster')
          || (o.apiVersion == 'postgresql.cnpg.io/v1' && o.kind == 'Pooler')
          || (o.apiVersion == 'k8s.mariadb.com/v1alpha1' && o.kind == 'MariaDB')
{{- range .Values.serviceFamilies.extra }}{{ range .engineRoots }}
          || (o.apiVersion == '{{ if .group }}{{ .group }}/{{ end }}{{ .version }}' && o.kind == '{{ .kind }}')
{{- range .via }}{{ if not (has (.group | default "") (list "" "apps" "batch")) }}
          || (o.apiVersion == '{{ if .group }}{{ .group }}/{{ end }}{{ .version }}' && o.kind == '{{ .kind }}')
{{- end }}{{ end }}{{ end }}{{ end }}
{{- end }}

{{- /*
kube-dc.managedServices.exemptNamespaces -- the ServiceAccount namespaces the
managed-services policies, the child mutator and the manager's gates treat as
PLATFORM identities: .Values.projectPolicies.protectManagedServices.
exemptServiceAccountNamespaces plus the namespace of every operator a
registered family declares (system:serviceaccount:<ns>:<name> in
serviceFamilies.extra[].operatorServiceAccounts). An engine operator writes
its engine's marked children inside the project namespace -- Strimzi's pod
sets, Secrets and Services as CNPG's Jobs and Secrets -- so registering a
family is what makes its operator a platform identity for the marker
policies; the same treatment cnpg-system and mariadb-system get by hand.
Renders a JSON list; consume with `fromJsonArray`.
*/}}
{{- define "kube-dc.managedServices.exemptNamespaces" -}}
{{- $out := list -}}
{{- range .Values.projectPolicies.protectManagedServices.exemptServiceAccountNamespaces }}{{ if not (has . $out) }}{{ $out = append $out . }}{{ end }}{{ end -}}
{{- range .Values.serviceFamilies.extra }}{{ range .operatorServiceAccounts }}{{ $parts := splitList ":" . }}{{ if eq (len $parts) 4 }}{{ $ns := index $parts 2 }}{{ if not (has $ns $out) }}{{ $out = append $out $ns }}{{ end }}{{ end }}{{ end }}{{ end -}}
{{ toJson $out }}
{{- end }}

{{- /*
kube-dc.serviceFamilies.validate -- every string in .Values.serviceFamilies.extra
is rendered into CEL and YAML literals (the forgery guard's apiVersion/kind
comparisons and operator carve-outs, the webhook rules, the reserved-key list),
and every SEMANTIC rule the manager enforces when it loads the registry
(internal/servicefamily) is mirrored here: Helm installs the policies before the
new manager runs, and during a rolling upgrade an old manager and a newly
widened policy would otherwise coexist (codex round 93). A value that fails
any check stops the render. Included by every template that consumes the list.
Renders nothing.
*/}}
{{- define "kube-dc.serviceFamilies.validate" -}}
{{- $label := "[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?" -}}
{{- $subdomain := printf "%s(\\.%s)*" $label $label -}}
{{- $groupRe := printf "^(%s)?$" $subdomain -}}
{{- $versionRe := "^v[0-9]+((alpha|beta)[0-9]+)?$" -}}
{{- $kindRe := "^[A-Z][A-Za-z0-9]*$" -}}
{{- $resourceRe := "^[a-z][a-z0-9]*$" -}}
{{- $saRe := printf "^system:serviceaccount:%s:%s$" $label $subdomain -}}
{{- $labelKeyRe := printf "^(%s/)?[A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?$" $subdomain -}}
{{- $pathRe := "^[A-Za-z0-9_-]+(\\.[A-Za-z0-9_-]+)*$" -}}
{{- /* The platform's own trust graph and the built-in engines: never a root or a hop of an extra family. */ -}}
{{- /* Reserved by GROUP and KIND / RESOURCE, whatever the version: a second served version of the same CRD is the same object. */ -}}
{{- $platformRoots := list "kamaji.clastix.io/TenantControlPlane" "k8s.kube-dc.com/KdcCluster" "k8s.kube-dc.com/KdcClusterDatastore" "db.kube-dc.com/KdcDatabase" "postgresql.cnpg.io/Cluster" "k8s.mariadb.com/MariaDB" -}}
{{- $builtinOps := list "postgresql.cnpg.io/backups" "postgresql.cnpg.io/scheduledbackups" "postgresql.cnpg.io/publications" "postgresql.cnpg.io/subscriptions" "postgresql.cnpg.io/databaseroles" "k8s.mariadb.com/backups" "k8s.mariadb.com/physicalbackups" "k8s.mariadb.com/restores" "k8s.mariadb.com/pointintimerecoveries" "k8s.mariadb.com/sqljobs" "k8s.mariadb.com/users" "k8s.mariadb.com/grants" "k8s.mariadb.com/databases" "k8s.mariadb.com/connections" "k8s.mariadb.com/maxscales" -}}
{{- $reservedSuffixes := list "kube-dc.com" "kamaji.clastix.io" "kubevirt.io" "x-k8s.io" -}}
{{- $kubeSystemGroups := list "" "apps" "batch" -}}
{{- /* Groups the reference gate judges with hand-written handlers (matched by group and resource before the registry): no extra family may declare operations or passthroughs there. */ -}}
{{- $fixedHandlerGroups := list "" "apps" "policy" "snapshot.storage.k8s.io" "objectbucket.io" "cdi.kubevirt.io" "kubevirt.io" "cert-manager.io" "k8s.mariadb.com" "postgresql.cnpg.io" -}}
{{- $names := dict -}}
{{- $roots := dict -}}
{{- $ops := dict -}}
{{- $opResources := dict -}}
{{- $customVia := dict -}}
{{- $pass := dict -}}
{{- $passExact := dict -}}
{{- /* A family is an API-group trust boundary: every custom group it touches (roots, custom vias, operations, passthroughs) is its alone. */ -}}
{{- $ownedGroups := dict "postgresql.cnpg.io" "postgresql" "k8s.mariadb.com" "mariadb" -}}
{{- /* Operator ServiceAccounts are unique across families, the built-ins' included. */ -}}
{{- $saOwners := dict "system:serviceaccount:cnpg-system:cnpg-cloudnative-pg" "postgresql" "system:serviceaccount:mariadb-system:mariadb-operator" "mariadb" -}}
{{- $deleteBy := dict -}}
{{- range .Values.serviceFamilies.extra }}
{{- $name := .name | default "" }}
{{- if not (regexMatch "^[a-z0-9]([a-z0-9-]*[a-z0-9])?$" $name) }}{{ fail (printf "serviceFamilies.extra: family name %q must be lowercase letters, digits and dashes" $name) }}{{ end }}
{{- if has $name (list "postgresql" "mariadb") }}{{ fail (printf "serviceFamilies.extra: %q is a built-in family and cannot be redeclared" $name) }}{{ end }}
{{- if hasKey $names $name }}{{ fail (printf "serviceFamilies.extra: family %q is declared twice" $name) }}{{ end }}
{{- $_ := set $names $name true }}
{{- $rootKinds := dict }}
{{- range .engineRoots }}
{{- $g := .group | default "" }}{{ $v := .version | default "" }}{{ $k := .kind | default "" }}
{{- if or (not (regexMatch $groupRe $g)) (gt (len $g) 253) }}{{ fail (printf "serviceFamilies.extra %s: engine root group %q is not a DNS subdomain" $name $g) }}{{ end }}
{{- if not (regexMatch $versionRe $v) }}{{ fail (printf "serviceFamilies.extra %s: engine root version %q is not an API version" $name $v) }}{{ end }}
{{- if not (regexMatch $kindRe $k) }}{{ fail (printf "serviceFamilies.extra %s: engine root kind %q is not a Kind" $name $k) }}{{ end }}
{{- if has $g $kubeSystemGroups }}{{ fail (printf "serviceFamilies.extra %s: engine root %s must be a custom resource, not a core/apps/batch kind" $name $k) }}{{ end }}
{{- range $reservedSuffixes }}{{ if or (eq $g .) (hasSuffix (printf ".%s" .) $g) }}{{ fail (printf "serviceFamilies.extra %s: engine root group %q is a platform API group; a family may not claim the platform's trust graph" $name $g) }}{{ end }}{{ end }}
{{- $gvk := printf "%s/%s/%s" $g $v $k }}
{{- if has (printf "%s/%s" $g $k) $platformRoots }}{{ fail (printf "serviceFamilies.extra %s: engine root %s is a platform or built-in root (in any version)" $name $gvk) }}{{ end }}
{{- $gk := printf "%s/%s" $g $k }}
{{- if and (hasKey $roots $gk) (ne (index $roots $gk) $name) }}{{ fail (printf "serviceFamilies.extra: engine root %s is declared by both %s and %s (in some version)" $gk (index $roots $gk) $name) }}{{ end }}
{{- $_ := set $roots $gk $name }}
{{- if and (hasKey $ownedGroups $g) (ne (index $ownedGroups $g) $name) }}{{ fail (printf "serviceFamilies.extra: API group %q is used by both %s and %s (engine root %s); a custom API group belongs to one family" $g (index $ownedGroups $g) $name $k) }}{{ end }}
{{- $_ := set $ownedGroups $g $name }}
{{- if hasKey $rootKinds $k }}{{ fail (printf "serviceFamilies.extra %s: engine root kind %q is declared twice (operations reference a root by kind)" $name $k) }}{{ end }}
{{- $_ := set $rootKinds $k true }}
{{- $seenVia := dict }}
{{- range .via }}
{{- $vg := .group | default "" }}{{ $vv := .version | default "" }}{{ $vk := .kind | default "" }}{{ $vr := .resource | default "" }}
{{- if or (not (regexMatch $groupRe $vg)) (gt (len $vg) 253) }}{{ fail (printf "serviceFamilies.extra %s: via kind group %q is not a DNS subdomain" $name $vg) }}{{ end }}
{{- if not (regexMatch $versionRe $vv) }}{{ fail (printf "serviceFamilies.extra %s: via kind version %q is not an API version" $name $vv) }}{{ end }}
{{- if not (regexMatch $kindRe $vk) }}{{ fail (printf "serviceFamilies.extra %s: via kind kind %q is not a Kind" $name $vk) }}{{ end }}
{{- if not (regexMatch $resourceRe $vr) }}{{ fail (printf "serviceFamilies.extra %s: via kind %s needs its plural `resource` (lowercase), got %q" $name $vk $vr) }}{{ end }}
{{- range $reservedSuffixes }}{{ if or (eq $vg .) (hasSuffix (printf ".%s" .) $vg) }}{{ fail (printf "serviceFamilies.extra %s: via kind group %q is a platform API group; a family may not walk through the platform's own objects" $name $vg) }}{{ end }}{{ end }}
{{- $vgvk := printf "%s/%s/%s" $vg $vv $vk }}
{{- if has (printf "%s/%s" $vg $vk) $platformRoots }}{{ fail (printf "serviceFamilies.extra %s: via kind %s is a platform or built-in root (in any version)" $name $vgvk) }}{{ end }}
{{- if eq $vgvk $gvk }}{{ fail (printf "serviceFamilies.extra %s: root %s lists itself as a via kind" $name $gvk) }}{{ end }}
{{- if hasKey $seenVia $vgvk }}{{ fail (printf "serviceFamilies.extra %s: via kind %s is listed twice under %s" $name $vgvk $gvk) }}{{ end }}
{{- $_ := set $seenVia $vgvk true }}
{{- if and (hasKey . "operatorCreatesChildren") (not (kindIs "bool" .operatorCreatesChildren)) }}{{ fail (printf "serviceFamilies.extra %s: via kind %s operatorCreatesChildren must be a boolean, not %q" $name $vk (toString .operatorCreatesChildren)) }}{{ end }}
{{- if and .operatorCreatesChildren (has $vg $kubeSystemGroups) }}{{ fail (printf "serviceFamilies.extra %s: via kind %s cannot set operatorCreatesChildren (its children are kube-system's; the carve-out would widen to platform-owned workloads)" $name $vk) }}{{ end }}
{{- $vgk := printf "%s/%s" $vg $vk }}
{{- if not (has $vg $kubeSystemGroups) }}
{{- if and (hasKey $customVia $vgk) (ne (index $customVia $vgk) $name) }}{{ fail (printf "serviceFamilies.extra: via kind %s is declared by both %s and %s; a custom controller kind belongs to one family" $vgk (index $customVia $vgk) $name) }}{{ end }}
{{- $_ := set $customVia $vgk $name }}
{{- if and (hasKey $ownedGroups $vg) (ne (index $ownedGroups $vg) $name) }}{{ fail (printf "serviceFamilies.extra: API group %q is used by both %s and %s (via kind %s); a custom API group belongs to one family" $vg (index $ownedGroups $vg) $name $vk) }}{{ end }}
{{- $_ := set $ownedGroups $vg $name }}
{{- end }}
{{- end }}
{{- end }}
{{- $familyKeys := dict }}
{{- range .selectorKeys }}
{{- /* Component lengths as k8s validates them: a prefix of at most 253, a name of at most 63 (the regex bounds the name). */ -}}
{{- $prefix := "" }}{{ if contains "/" . }}{{ $prefix = index (splitList "/" .) 0 }}{{ end }}
{{- if or (not (regexMatch $labelKeyRe .)) (gt (len $prefix) 253) }}{{ fail (printf "serviceFamilies.extra %s: selector key %q is not a valid label key" $name .) }}{{ end }}
{{- if or (hasPrefix "services.kube-dc.com/" .) (eq . "kube-dc.com/managed-db") }}{{ fail (printf "serviceFamilies.extra %s: selector key %q is a platform marker, not an operator's selector" $name .) }}{{ end }}
{{- $_ := set $familyKeys . true }}
{{- end }}
{{- range .operatorServiceAccounts }}
{{- $saName := "" }}{{ if eq (len (splitList ":" .)) 4 }}{{ $saName = index (splitList ":" .) 3 }}{{ end }}
{{- if or (not (regexMatch $saRe .)) (gt (len $saName) 253) }}{{ fail (printf "serviceFamilies.extra %s: operator %q is not system:serviceaccount:<ns>:<name>" $name .) }}{{ end }}
{{- if and (hasKey $saOwners .) (ne (index $saOwners .) $name) }}{{ fail (printf "serviceFamilies.extra: operator %s is declared by both %s and %s; an operator ServiceAccount belongs to one family" . (index $saOwners .) $name) }}{{ end }}
{{- $_ := set $saOwners . $name }}
{{- end }}
{{- $familyOps := dict }}
{{- range .passthroughResources }}
{{- $pg := .group | default "" }}{{ $pv := .version | default "" }}{{ $pr := .resource | default "" }}
{{- if or (not (regexMatch $groupRe $pg)) (gt (len $pg) 253) }}{{ fail (printf "serviceFamilies.extra %s: passthrough group %q is not a DNS subdomain" $name $pg) }}{{ end }}
{{- if not (regexMatch $versionRe $pv) }}{{ fail (printf "serviceFamilies.extra %s: passthrough version %q is not an API version" $name $pv) }}{{ end }}
{{- if not (regexMatch $resourceRe $pr) }}{{ fail (printf "serviceFamilies.extra %s: passthrough resource %q is not a resource name" $name $pr) }}{{ end }}
{{- if or (has $pg $kubeSystemGroups) (has $pg $fixedHandlerGroups) (has $pg $reservedSuffixes) }}{{ fail (printf "serviceFamilies.extra %s: passthrough group %q is a core/apps/batch group or one gated by the platform's own handlers" $name $pg) }}{{ end }}
{{- range $reservedSuffixes }}{{ if hasSuffix (printf ".%s" .) $pg }}{{ fail (printf "serviceFamilies.extra %s: passthrough group %q is a platform API group" $name $pg) }}{{ end }}{{ end }}
{{- $pgr := printf "%s/%s" $pg $pr }}
{{- if has $pgr $builtinOps }}{{ fail (printf "serviceFamilies.extra %s: passthrough %s is a built-in operation (in any version)" $name $pgr) }}{{ end }}
{{- if hasKey $opResources $pgr }}{{ fail (printf "serviceFamilies.extra %s: passthrough %s is an operation of %s (in some version); a resource has one classification across versions" $name $pgr (index $opResources $pgr)) }}{{ end }}
{{- if and (hasKey $pass $pgr) (ne (index $pass $pgr) $name) }}{{ fail (printf "serviceFamilies.extra: passthrough %s is declared by both %s and %s" $pgr (index $pass $pgr) $name) }}{{ end }}
{{- $_ := set $pass $pgr $name }}
{{- $pgvr := printf "%s/%s/%s" $pg $pv $pr }}
{{- if hasKey $passExact $pgvr }}{{ fail (printf "serviceFamilies.extra %s: passthrough %s is declared twice" $name $pgvr) }}{{ end }}
{{- $_ := set $passExact $pgvr true }}
{{- if and (hasKey $ownedGroups $pg) (ne (index $ownedGroups $pg) $name) }}{{ fail (printf "serviceFamilies.extra: API group %q is used by both %s and %s (passthrough %s); a custom API group belongs to one family" $pg (index $ownedGroups $pg) $name $pr) }}{{ end }}
{{- $_ := set $ownedGroups $pg $name }}
{{- end }}
{{- range .operations }}
{{- $og := .group | default "" }}{{ $ov := .version | default "" }}{{ $or := .resource | default "" }}
{{- if or (not (regexMatch $groupRe $og)) (gt (len $og) 253) }}{{ fail (printf "serviceFamilies.extra %s: operation group %q is not a DNS subdomain" $name $og) }}{{ end }}
{{- if not (regexMatch $versionRe $ov) }}{{ fail (printf "serviceFamilies.extra %s: operation version %q is not an API version" $name $ov) }}{{ end }}
{{- if not (regexMatch $resourceRe $or) }}{{ fail (printf "serviceFamilies.extra %s: operation resource %q is not a resource name" $name $or) }}{{ end }}
{{- if or (has $og $kubeSystemGroups) (has $og $fixedHandlerGroups) (has $og $reservedSuffixes) }}{{ fail (printf "serviceFamilies.extra %s: operation group %q is a core/apps/batch group or one gated by the platform's own handlers; a family's operations live in its own API group" $name $og) }}{{ end }}
{{- range $reservedSuffixes }}{{ if hasSuffix (printf ".%s" .) $og }}{{ fail (printf "serviceFamilies.extra %s: operation group %q is a platform API group" $name $og) }}{{ end }}{{ end }}
{{- $gvr := printf "%s/%s/%s" $og $ov $or }}
{{- $ogr := printf "%s/%s" $og $or }}
{{- if has $ogr $builtinOps }}{{ fail (printf "serviceFamilies.extra %s: operation %s belongs to a built-in family (in any version)" $name $gvr) }}{{ end }}
{{- if hasKey $ops $gvr }}{{ fail (printf "serviceFamilies.extra: operation %s is declared by both %s and %s" $gvr (index $ops $gvr) $name) }}{{ end }}
{{- if and (hasKey $opResources $ogr) (ne (index $opResources $ogr) $name) }}{{ fail (printf "serviceFamilies.extra: operation resource %s is declared by both %s and %s (in some version)" $ogr (index $opResources $ogr) $name) }}{{ end }}
{{- if hasKey $pass $ogr }}{{ fail (printf "serviceFamilies.extra %s: %s is both an operation and a passthrough resource (in some version); a resource has one classification across versions" $name $ogr) }}{{ end }}
{{- $_ := set $ops $gvr $name }}
{{- $_ := set $opResources $ogr $name }}
{{- if and (hasKey $ownedGroups $og) (ne (index $ownedGroups $og) $name) }}{{ fail (printf "serviceFamilies.extra: API group %q is used by both %s and %s (operation %s); a custom API group belongs to one family" $og (index $ownedGroups $og) $name $or) }}{{ end }}
{{- $_ := set $ownedGroups $og $name }}
{{- $del := .delete | default false }}
{{- if and (hasKey $deleteBy $ogr) (ne (index $deleteBy $ogr) $del) }}{{ fail (printf "serviceFamilies.extra %s: operation %s declares delete differently across versions; deletion is judged per resource" $name $ogr) }}{{ end }}
{{- $_ := set $deleteBy $ogr $del }}
{{- if not (hasKey $rootKinds (.root | default "")) }}{{ fail (printf "serviceFamilies.extra %s: operation %s names root %q, which the family does not declare" $name $or (.root | default "")) }}{{ end }}
{{- if and (hasKey . "delete") (not (kindIs "bool" .delete)) }}{{ fail (printf "serviceFamilies.extra %s: operation %s delete must be a boolean" $name $or) }}{{ end }}
{{- if and (hasKey . "allowMissingReference") (not (kindIs "bool" .allowMissingReference)) }}{{ fail (printf "serviceFamilies.extra %s: operation %s allowMissingReference must be a boolean" $name $or) }}{{ end }}
{{- $ref := .engineRef | default "" }}
{{- if hasPrefix "label:" $ref }}
{{- $key := trimPrefix "label:" $ref }}
{{- $kprefix := "" }}{{ if contains "/" $key }}{{ $kprefix = index (splitList "/" $key) 0 }}{{ end }}
{{- if or (not (regexMatch $labelKeyRe $key)) (gt (len $kprefix) 253) }}{{ fail (printf "serviceFamilies.extra %s: operation %s engineRef label key %q is not a valid label key" $name $or $key) }}{{ end }}
{{- /* The key a tenant would set to aim an operation at an engine must be one the platform reserves (the manager enforces the same). */ -}}
{{- if not (hasKey $familyKeys $key) }}{{ fail (printf "serviceFamilies.extra %s: operation %s references its engine by label %q, which is not among the family's selectorKeys (it must be reserved)" $name $or $key) }}{{ end }}
{{- else if not (regexMatch $pathRe $ref) }}{{ fail (printf "serviceFamilies.extra %s: operation %s engineRef %q is neither a dotted field path nor label:<key>" $name $or $ref) }}
{{- end }}
{{- end }}
{{- end }}
{{- /* Second pass: a via kind of one family may not be a root of another. */ -}}
{{- range .Values.serviceFamilies.extra }}
{{- $name := .name }}
{{- range .engineRoots }}
{{- range .via }}
{{- $vgk := printf "%s/%s" (.group | default "") .kind }}
{{- if hasKey $roots $vgk }}{{ fail (printf "serviceFamilies.extra %s: via kind %s is an engine root of %s (in some version); a kind is a root or a hop, never both" $name $vgk (index $roots $vgk)) }}{{ end }}
{{- end }}
{{- end }}
{{- end }}
{{- end }}

{{- /*
kube-dc.serviceFamilies.validateInstanceWrites -- mirrors the manager's rules for
a root's instanceServiceAccount / instanceWrites (internal/servicefamily): the
template is a DNS-label affix around exactly one {{instance}}; a write is a
status subresource of one of the family's operation resources, or a core
Secret/ConfigMap without subresource; writes need an account. The affixes and
resources render into CEL and YAML literals. Renders nothing.
*/}}
{{- /*
kube-dc.serviceFamilies.validatePodConditions -- the condition types an
instance account may set on its own member pods (pods/status): 1-8 qualified
<domain>/<name> types, none of Kubernetes' or the platform's, each once. The
manager refuses the same (internal/servicefamily validConditionType).
*/}}
{{- define "kube-dc.serviceFamilies.validatePodConditions" -}}
{{- $condRe := `^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)+/[A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?$` -}}
{{- $family := .family -}}
{{- if or (not .types) (gt (len .types) 8) }}{{ fail (printf "serviceFamilies.extra %s: instance write pods/status must name 1-8 conditionTypes the account may set" $family) }}{{ end }}
{{- $seen := list }}
{{- range $t := .types }}
{{- if or (not (kindIs "string" $t)) (not (regexMatch $condRe $t)) (gt (len $t) 316) }}{{ fail (printf "serviceFamilies.extra %s: pod condition type %q must be a qualified <domain>/<name>" $family (toString $t)) }}{{ end }}
{{- $prefix := index (splitList "/" $t) 0 }}
{{- range $r := list "kubernetes.io" "k8s.io" "kube-dc.com" }}{{ if or (eq $prefix $r) (hasSuffix (printf ".%s" $r) $prefix) }}{{ fail (printf "serviceFamilies.extra %s: pod condition type %q belongs to Kubernetes or the platform" $family $t) }}{{ end }}{{ end }}
{{- if has $t $seen }}{{ fail (printf "serviceFamilies.extra %s: pod condition type %q is listed twice" $family $t) }}{{ end }}
{{- $seen = append $seen $t }}
{{- end }}
{{- end }}

{{- define "kube-dc.serviceFamilies.validateInstanceWrites" -}}
{{- $affixRe := "^[a-z0-9-]*$" -}}
{{- $resourceRe := "^[a-z][a-z0-9]*$" -}}
{{- $groupRe := "^([a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?(\\.[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?)*)?$" -}}
{{- range .Values.serviceFamilies.extra }}
{{- $family := . }}
{{- range .engineRoots }}
{{- $sa := .instanceServiceAccount | default "" }}
{{- if $sa }}
{{- $parts := splitList "{{instance}}" $sa }}
{{- if ne (len $parts) 2 }}{{ fail (printf "serviceFamilies.extra %s: root %s instanceServiceAccount %q must contain exactly one {{instance}}" $family.name .kind $sa) }}{{ end }}
{{- if not (regexMatch $affixRe (index $parts 0)) }}{{ fail (printf "serviceFamilies.extra %s: root %s instanceServiceAccount prefix %q is not a DNS-label affix" $family.name .kind (index $parts 0)) }}{{ end }}
{{- if not (regexMatch $affixRe (index $parts 1)) }}{{ fail (printf "serviceFamilies.extra %s: root %s instanceServiceAccount suffix %q is not a DNS-label affix" $family.name .kind (index $parts 1)) }}{{ end }}
{{- if hasPrefix "-" (index $parts 0) }}{{ fail (printf "serviceFamilies.extra %s: root %s instanceServiceAccount prefix %q may not start with a hyphen" $family.name .kind (index $parts 0)) }}{{ end }}
{{- if hasSuffix "-" (index $parts 1) }}{{ fail (printf "serviceFamilies.extra %s: root %s instanceServiceAccount suffix %q may not end with a hyphen" $family.name .kind (index $parts 1)) }}{{ end }}
{{- if gt (add (len (index $parts 0)) (len (index $parts 1))) 190 }}{{ fail (printf "serviceFamilies.extra %s: root %s instanceServiceAccount %q: prefix and suffix may total at most 190 characters" $family.name .kind $sa) }}{{ end }}
{{- end }}
{{- if and (.instanceWrites | default list) (not $sa) }}{{ fail (printf "serviceFamilies.extra %s: root %s declares instanceWrites without an instanceServiceAccount" $family.name .kind) }}{{ end }}
{{- $seenWrites := list }}
{{- range (.instanceWrites | default list) }}
{{- $g := .group | default "" }}
{{- $sub := .subresource | default "" }}
{{- $key := printf "%s/%s/%s" $g (.resource | default "") $sub }}
{{- if has $key $seenWrites }}{{ fail (printf "serviceFamilies.extra %s: instance write %s is declared twice" $family.name $key) }}{{ end }}
{{- $seenWrites = append $seenWrites $key }}
{{- if not (regexMatch $groupRe $g) }}{{ fail (printf "serviceFamilies.extra %s: instance write group %q is not an API group" $family.name $g) }}{{ end }}
{{- if not (regexMatch $resourceRe (.resource | default "")) }}{{ fail (printf "serviceFamilies.extra %s: instance write resource %q is not a resource name" $family.name (.resource | default "")) }}{{ end }}
{{- $types := .conditionTypes | default list }}
{{- if and $types (not (and (eq $g "") (eq .resource "pods") (eq $sub "status"))) }}{{ fail (printf "serviceFamilies.extra %s: instance write %s/%s: conditionTypes apply only to pods/status" $family.name .resource $sub) }}{{ end }}
{{- if and (eq $g "") (eq .resource "pods") (eq $sub "status") }}
{{- include "kube-dc.serviceFamilies.validatePodConditions" (dict "family" $family.name "types" $types) }}
{{- else if eq $g "" }}
{{- if or $sub (not (has .resource (list "secrets" "configmaps"))) }}{{ fail (printf "serviceFamilies.extra %s: core instance write %q: only secrets and configmaps, without subresource, or the declared conditions of its own pods (pods/status)" $family.name .resource) }}{{ end }}
{{- else }}
{{- if ne $sub "status" }}{{ fail (printf "serviceFamilies.extra %s: instance write %s/%s: outside core only a status subresource" $family.name .resource $sub) }}{{ end }}
{{- $known := false }}
{{- $wr := .resource }}
{{- range ($family.operations | default list) }}{{ if and (eq (.group | default "") $g) (eq .resource $wr) }}{{ $known = true }}{{ end }}{{ end }}
{{- if not $known }}{{ fail (printf "serviceFamilies.extra %s: instance write %s.%s/status must be one of the family's operation resources" $family.name .resource $g) }}{{ end }}
{{- end }}
{{- end }}
{{- end }}
{{- end }}
{{- end }}

{{- /*
kube-dc.serviceFamilies.instanceIdentityCEL -- a CEL expression true when the
request's user is shaped like a registered root's instance account in the
request's namespace ("false" when no family declares one). Shape only: the
manager's instance-write judge proves provenance by UID. Used by the webhook
stanza that routes core writes and by the policies that hand them over.
*/}}
{{- define "kube-dc.serviceFamilies.instanceIdentityCEL" -}}
{{- $terms := list -}}
{{- range .Values.serviceFamilies.extra }}{{ range .engineRoots }}{{ if and (.instanceServiceAccount | default "") (.instanceWrites | default list) }}
{{- $parts := splitList "{{instance}}" .instanceServiceAccount }}
{{- $terms = append $terms (printf "(request.userInfo.username.startsWith('system:serviceaccount:' + request.namespace + ':%s') && request.userInfo.username.endsWith('%s') && size(request.userInfo.username) > size('system:serviceaccount:' + request.namespace + ':%s%s'))" (index $parts 0) (index $parts 1) (index $parts 0) (index $parts 1)) }}
{{- end }}{{ end }}{{ end }}
{{- if $terms }}({{ join " || " $terms }}){{ else }}false{{ end }}
{{- end }}

{{- /*
kube-dc.serviceFamilies.instanceStatusWrites -- JSON list of {group, resource}
for every registered root's status instance writes; instanceCoreWrites -- JSON
list of core resource names.
*/}}
{{- define "kube-dc.serviceFamilies.instanceStatusWrites" -}}
{{- $out := list -}}
{{- /* Operation-resource statuses only. That stanza is scoped by resource
       alone -- ANY identity's write of those custom resources is judged --
       which is right for a family's own operation CRs and wrong for the core
       group: pods/status would put every kubelet status update in a project
       namespace behind a fail-closed webhook. The core writes have their own
       identity-scoped stanzas (instanceCoreWrites, instancePodConditionWrites). */}}
{{- range .Values.serviceFamilies.extra }}{{ range .engineRoots }}{{ if .instanceServiceAccount }}{{ range (.instanceWrites | default list) }}{{ if and (eq (.subresource | default "") "status") (ne (.group | default "") "") }}{{ $out = append $out (dict "group" .group "resource" .resource) }}{{ end }}{{ end }}{{ end }}{{ end }}{{ end -}}
{{ toJson $out }}
{{- end }}
{{- define "kube-dc.serviceFamilies.instanceCoreWrites" -}}
{{- $out := list -}}
{{- range .Values.serviceFamilies.extra }}{{ range .engineRoots }}{{ if .instanceServiceAccount }}{{ range (.instanceWrites | default list) }}{{ if and (eq (.group | default "") "") (not (.subresource | default "")) (not (has .resource $out)) }}{{ $out = append $out .resource }}{{ end }}{{ end }}{{ end }}{{ end }}{{ end -}}
{{ toJson $out }}
{{- end }}
{{- /*
kube-dc.serviceFamilies.instancePodConditionWrites -- "true" when a registered
root lets its instance account set declared conditions of its own pods
(pods/status); empty otherwise.
*/}}
{{- define "kube-dc.serviceFamilies.instancePodConditionWrites" -}}
{{- $out := false -}}
{{- range .Values.serviceFamilies.extra }}{{ range .engineRoots }}{{ if .instanceServiceAccount }}{{ range (.instanceWrites | default list) }}{{ if and (eq (.group | default "") "") (eq .resource "pods") (eq (.subresource | default "") "status") }}{{ $out = true }}{{ end }}{{ end }}{{ end }}{{ end }}{{ end -}}
{{- if $out }}true{{ end -}}
{{- end }}

{{- /*
kube-dc.instanceWrites.handoff -- PHASE 2 of the instance-write judge: a
matchCondition that hands the core writes (Secrets/ConfigMaps) of a registered
family's in-project instance account over to the managed-instance-objects
webhook, which judges them with UID-verified provenance. Rendered only when
projectPolicies.protectManagedServices.instanceWritesJudgedByWebhook is true
and some family declares such writes; the shape of the account name selects
the request, the webhook proves it. From manager.webhook.narrowGatesHandoffPhase 1
only writes of MARKED objects (old or new) are handed over (_narrow-gates.tpl):
an instance account's unmarked writes are judged by these policies as any
project identity's, so the webhook can be selected on the marker at phase 2.
Renders nothing otherwise.
*/}}
{{- define "kube-dc.instanceWrites.handoff" -}}
{{- $cores := include "kube-dc.serviceFamilies.instanceCoreWrites" . | fromJsonArray -}}
{{- if and .Values.projectPolicies.protectManagedServices.instanceWritesJudgedByWebhook $cores }}
- name: exclude-instance-account-core-writes
  expression: |-
    !({{ include "kube-dc.serviceFamilies.instanceIdentityCEL" . }} &&
      request.resource.group == '' && request.resource.resource in {{ toJson $cores }} &&
      (!has(request.subResource) || request.subResource == ''){{ include "kube-dc.narrowGates.markedClause" . }})
{{- end }}
{{- end }}

{{- /*
kube-dc.instancePodConditions.handoff -- the same phase-2 hand-off for the
pod conditions an instance account sets on its own member pods. It belongs to
the OBJECT policy ONLY. The MARKER policies must keep judging pods/status,
because a pod's status update can carry labels (the pod status strategy
resets spec and ownerReferences, not metadata.labels) and the judging webhook
stanza only sees MARKED pods: excluding the markers policy as well would
leave a status write on an UNMARKED pod judged by nobody, and an account
merely shaped like an instance account could stamp an engine's selector key
(mysql.oracle.com/cluster, cnpg.io/cluster, strimzi.io/cluster) on its own
pod -- the EndpointSlice controller would then route that engine's traffic to
it, and the family's capacity inventory would refuse the instance. The
legitimate gate write changes no label, so the markers policy admits it
unchanged.
*/}}
{{- define "kube-dc.instancePodConditions.handoff" -}}
{{- if and .Values.projectPolicies.protectManagedServices.instancePodConditionsJudgedByWebhook (include "kube-dc.serviceFamilies.instancePodConditionWrites" .) }}
- name: exclude-instance-account-pod-conditions
  expression: |-
    !({{ include "kube-dc.serviceFamilies.instanceIdentityCEL" . }} &&
      request.resource.group == '' && request.resource.resource == 'pods' &&
      has(request.subResource) && request.subResource == 'status')
{{- end }}
{{- end }}

{{- /*
kube-dc.markingServiceAccounts -- the exact service accounts whose CREATEs keep
the reserved labels they carry (KUBE_DC_MARKING_SERVICE_ACCOUNTS): db-manager,
and every registered family's operator. An operator creates children from
its root's labels, the platform's markers included; the child mutator strips
those from an object whose owner is not marked -- a StatefulSet template
claim, a Strimzi data claim (no owner reference at all) -- and the operator's
next reconcile, which puts them back, is a marker introduction the policy
refuses (measured on stage: a Kafka never reached Ready). A tenant cannot make
an operator copy markers: only the platform's roots carry them.
*/}}
{{- define "kube-dc.markingServiceAccounts" -}}
{{- $out := list (printf "system:serviceaccount:%s:%s" .Release.Namespace (include "kube-dc.dbmanager.fullname" .)) -}}
{{- range .Values.serviceFamilies.extra }}{{ range .operatorServiceAccounts }}{{ if not (has . $out) }}{{ $out = append $out . }}{{ end }}{{ end }}{{ end -}}
{{ join "," $out }}
{{- end }}

{{/* The webhook and policy handoff must select exactly the same controller. */}}
{{- define "kube-dc.publicationESO.serviceAccount" -}}
{{- $sa := .Values.managedServiceCredentials.esoServiceAccount | default "system:serviceaccount:external-secrets-system:external-secrets" -}}
{{- if not (regexMatch "^system:serviceaccount:[a-z0-9]([-a-z0-9]*[a-z0-9])?:[a-z0-9]([-a-z0-9.]*[a-z0-9])?$" $sa) }}{{ fail "managedServiceCredentials.esoServiceAccount must be one exact ServiceAccount username" }}{{ end -}}
{{- $sa -}}
{{- end -}}
{{- define "kube-dc.publicationWrites.handoff" -}}
{{- if .Values.projectPolicies.protectManagedServices.publicationWritesJudgedByWebhook }}
- name: publication-writes-judged-by-webhook
  expression: |-
    !(request.userInfo.username == '{{ include "kube-dc.publicationESO.serviceAccount" . }}' &&
      ((request.resource.group == '' && request.resource.resource == 'secrets' && (!has(request.subResource) || request.subResource == '')) ||
       (request.resource.group == 'external-secrets.io' && request.resource.resource == 'externalsecrets' && has(request.subResource) && request.subResource == 'status')){{ include "kube-dc.narrowGates.markedClause" . }})
{{- end }}
{{- end }}

{{/*
PAYG billing, per installation (billing.payg.enabled; unset means off).

kube-dc.billing.paygEnabled is "true" or empty. kube-dc.billing.serviceURL and
kube-dc.billing.caIssuerName are the backend's EFFECTIVE link to the billing
service, and every template reads them instead of billing.service directly:

- PAYG off: both are empty, whatever billing.service says. An installation
  that bills elsewhere must not get half of PAYG -- a stray url would register
  the admin policy routes and the tenant price quotes against a service that
  bills nobody.
- PAYG on, no url: the in-cluster metering deployment's billing API, verified
  through the kube-dc-billing-ca-issuer ClusterIssuer unless caIssuer.name or
  caSecretName names the CA some other way.
- PAYG on, url set: that url, with caIssuer.name (or caSecretName) as given.

The switch is TRI-STATE on purpose. Unset is off, but an installation that
set billing.service.* before the switch existed was running PAYG; upgrading it
with the switch unset would silently drop its billing wiring, routes and
pages. So unset plus any billing.service link value fails the render and asks
for an explicit true or false.

Every nested map is read through `default dict`: an override that sets one of
them to null must not turn into a nil-pointer template error.
*/}}
{{- define "kube-dc.billing.paygEnabled" -}}
{{- $billing := .Values.billing | default dict -}}
{{- $payg := $billing.payg | default dict -}}
{{- $service := $billing.service | default dict -}}
{{- $caIssuer := $service.caIssuer | default dict -}}
{{- $explicit := and (hasKey $payg "enabled") (not (kindIs "invalid" $payg.enabled)) -}}
{{- if not $explicit -}}
{{- $set := "" -}}
{{- if $service.url -}}{{- $set = "billing.service.url" -}}
{{- else if $caIssuer.name -}}{{- $set = "billing.service.caIssuer.name" -}}
{{- else if $service.caSecretName -}}{{- $set = "billing.service.caSecretName" -}}
{{- end -}}
{{- if $set -}}
{{- fail (printf "%s is set: set billing.payg.enabled explicitly — true to keep PAYG, false to turn it off (see docs/platform/payg-billing.md)" $set) -}}
{{- end -}}
{{- else -}}
{{- $value := toString $payg.enabled -}}
{{- if not (has $value (list "true" "false")) -}}
{{- fail (printf "billing.payg.enabled must be true or false, got %q" $value) -}}
{{- end -}}
{{- if eq $value "true" -}}
true
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "kube-dc.billing.serviceURL" -}}
{{- if include "kube-dc.billing.paygEnabled" . -}}
{{- ((.Values.billing | default dict).service | default dict).url | default "https://kube-dc-metering.monitoring.svc.cluster.local:8443/internal/billing/v1" -}}
{{- end -}}
{{- end -}}

{{- define "kube-dc.billing.caIssuerName" -}}
{{- if include "kube-dc.billing.paygEnabled" . -}}
{{- $service := (.Values.billing | default dict).service | default dict -}}
{{- $issuer := ($service.caIssuer | default dict).name -}}
{{- if $issuer -}}
{{- $issuer -}}
{{- else if and (not $service.url) (not $service.caSecretName) -}}
kube-dc-billing-ca-issuer
{{- end -}}
{{- end -}}
{{- end -}}

{{- /*
managed-references.kube-dc.com -- CEL shared by the reference gate's
matchConditions (manager-webhook.yaml) and the policies that carry its pure
checks (vap-managed-references.yaml). docs/prd/admission-webhooks-must-not-block-the-platform.md,
step 2. Each helper renders ONE line, so it can sit inside a folded scalar.

platformIdentityCEL is internal/webhook/core platformIdentity() exactly: the
cluster-admin groups, a node (in system:nodes AND named system:node:<name>),
the control-plane users, and every ServiceAccount in the derived exempt
namespace list the manager is given (MANAGED_SERVICES_EXEMPT_SA_NAMESPACES).
Every handler of the gate that starts with "platform identity -> allowed" is
skipped for these identities by the API server instead.
*/}}
{{- define "kube-dc.managedReferences.platformIdentityCEL" -}}
((has(request.userInfo.groups) && request.userInfo.groups.exists(g, g == 'system:masters' || g == 'platform:admin')) || (has(request.userInfo.groups) && 'system:nodes' in request.userInfo.groups && has(request.userInfo.username) && request.userInfo.username.startsWith('system:node:')) || (has(request.userInfo.username) && (request.userInfo.username.startsWith('system:kube-') || request.userInfo.username == 'system:apiserver' || [{{ range $i, $ns := (include "kube-dc.managedServices.exemptNamespaces" . | fromJsonArray) }}{{ if $i }}, {{ end }}'system:serviceaccount:{{ $ns }}:'{{ end }}].exists(p, request.userInfo.username.startsWith(p)))))
{{- end }}

{{- /* nodeIdentityCEL is isNode(): a kubelet, in system:nodes and named
system:node:<name>. */}}
{{- define "kube-dc.managedReferences.nodeIdentityCEL" -}}
(has(request.userInfo.groups) && 'system:nodes' in request.userInfo.groups && has(request.userInfo.username) && request.userInfo.username.startsWith('system:node:'))
{{- end }}

{{- /* cloneIdentityCEL is cloneIdentity() (= scaleIdentity()): the cluster-admin
groups and the exempt ServiceAccount namespaces WITHOUT kube-system, nodes and
the control plane -- their controllers create claims and snapshots from
tenant-written templates. */}}
{{- define "kube-dc.managedReferences.cloneIdentityCEL" -}}
((has(request.userInfo.groups) && request.userInfo.groups.exists(g, g == 'system:masters' || g == 'platform:admin')) || (has(request.userInfo.username) && [{{ $first := true }}{{ range (include "kube-dc.managedServices.exemptNamespaces" . | fromJsonArray) }}{{ if ne . "kube-system" }}{{ if not $first }}, {{ end }}{{ $first = false }}'system:serviceaccount:{{ . }}:'{{ end }}{{ end }}].exists(p, request.userInfo.username.startsWith(p))))
{{- end }}

{{- /* changedCEL (dict "path" (list "spec" "source")) is the negation of the
handler's guardedUnchanged() for one field of an UPDATE: presence differs, or
both present and unequal. Built from has() only, so it never errors on an
absent parent and never compares a schema object to a literal. */}}
{{- define "kube-dc.managedReferences.changedCEL" -}}
{{- $newHas := list -}}{{- $oldHas := list -}}{{- $prefix := "" -}}
{{- range .path }}{{ $prefix = printf "%s.%s" $prefix . }}{{ $newHas = append $newHas (printf "has(object%s)" $prefix) }}{{ $oldHas = append $oldHas (printf "has(oldObject%s)" $prefix) }}{{ end -}}
(({{ join " && " $newHas }}) != ({{ join " && " $oldHas }}) || (({{ join " && " $newHas }}) && object{{ $prefix }} != oldObject{{ $prefix }}))
{{- end }}

{{- /* metadataOnlyUpdateCEL: an UPDATE that changes nothing but finalizers,
ownerReferences and server bookkeeping (resourceVersion, managedFields,
generation) -- every top-level field other than metadata and status is
unchanged, and so are labels and annotations. Garbage collection, the PVC
protection controller, the Job controller and namespace teardown write
exactly these (rule 2 of the PRD). */}}
{{- define "kube-dc.managedReferences.metadataOnlyUpdateCEL" -}}
(request.operation == 'UPDATE' && object.all(k, k == 'metadata' || k == 'status' || (k in oldObject && object[k] == oldObject[k])) && oldObject.all(k, k == 'metadata' || k == 'status' || k in object) && (has(object.metadata.labels) ? object.metadata.labels : {}) == (has(oldObject.metadata.labels) ? oldObject.metadata.labels : {}) && (has(object.metadata.annotations) ? object.metadata.annotations : {}) == (has(oldObject.metadata.annotations) ? oldObject.metadata.annotations : {}))
{{- end }}

{{- /* mariadbSelectorLabelsCEL: the pod carries mariadb-operator's selector
labels (app.kubernetes.io/name=mariadb and a non-empty
app.kubernetes.io/instance), the only labels refuseMariadbSelector() looks
up. */}}
{{- define "kube-dc.managedReferences.mariadbSelectorLabelsCEL" -}}
(has(object.metadata.labels) && 'app.kubernetes.io/name' in object.metadata.labels && object.metadata.labels['app.kubernetes.io/name'] == 'mariadb' && 'app.kubernetes.io/instance' in object.metadata.labels && object.metadata.labels['app.kubernetes.io/instance'] != '')
{{- end }}

{{- /* families: what the extra service families route to the gate, as JSON.
groups: {group: true when any operation there is judged on DELETE};
registered: ["group|version|resource"] of every operation; known and
deleteKnown: ["group|resource"] of every operation, and of those judged on
DELETE in any version; passthrough: ["group|resource"]; ops: the operations. */}}
{{- define "kube-dc.managedReferences.families" -}}
{{- include "kube-dc.serviceFamilies.validate" . -}}
{{- $groups := dict -}}{{- $registered := list -}}{{- $known := list -}}{{- $deleteKnown := list -}}{{- $passthrough := list -}}{{- $ops := list -}}
{{- range .Values.serviceFamilies.extra -}}
{{- range (.operations | default list) -}}
{{- $g := .group | default "" -}}
{{- $_ := set $groups $g (or (index $groups $g | default false) (.delete | default false)) -}}
{{- $registered = append $registered (printf "%s|%s|%s" $g .version .resource) | uniq -}}
{{- $known = append $known (printf "%s|%s" $g .resource) | uniq -}}
{{- if .delete }}{{ $deleteKnown = append $deleteKnown (printf "%s|%s" $g .resource) | uniq }}{{ end -}}
{{- $ops = append $ops (dict "group" $g "version" .version "resource" .resource "delete" (.delete | default false)) -}}
{{- end -}}
{{- range (.passthroughResources | default list) -}}
{{- $g := .group | default "" -}}
{{- if not (hasKey $groups $g) }}{{ $_ := set $groups $g false }}{{ end -}}
{{- $passthrough = append $passthrough (printf "%s|%s" $g .resource) | uniq -}}
{{- end -}}
{{- end -}}
{{- toJson (dict "groups" $groups "registered" $registered "known" $known "deleteKnown" $deleteKnown "passthrough" $passthrough "ops" $ops) -}}
{{- end }}

{{- /* celList renders a list of strings as a CEL list literal. */}}
{{- define "kube-dc.managedReferences.celList" -}}
[{{ range $i, $s := . }}{{ if $i }}, {{ end }}'{{ $s }}'{{ end }}]
{{- end }}

{{/*
GOMEMLIMIT for a Go container from its memory limit: the Go runtime's soft
memory limit, so the garbage collector works harder before the container
reaches its cgroup limit instead of letting the heap grow to ~2x the live set
(GOGC=100). Input: dict "limit" (a resources.limits.memory quantity),
"percent" (of the limit, 50-95) and "explicit" (a GOMEMLIMIT value that wins
when set, e.g. "7GiB"). Output: the explicit value, or the limit's bytes times
percent/100 as a plain byte count (GOMEMLIMIT accepts a bare number of bytes),
or "" when there is no limit. Only integer quantities with a binary or decimal
suffix (Ki Mi Gi Ti, or k M G T as Kubernetes spells them) or none are
understood; any other limit needs an explicit value.
*/}}
{{- define "kube-dc.goMemLimit" -}}
{{- if .explicit -}}
{{- .explicit -}}
{{- else if .limit -}}
{{- $q := toString .limit -}}
{{- if not (regexMatch "^[0-9]+(Ki|Mi|Gi|Ti|k|M|G|T)?$" $q) -}}
{{- fail (printf "cannot derive GOMEMLIMIT from memory limit %q: use an integer quantity such as 8Gi, or set the explicit GOMEMLIMIT value" $q) -}}
{{- end -}}
{{- $percent := int (.percent | default 88) -}}
{{- if or (lt $percent 50) (gt $percent 95) -}}
{{- fail (printf "goMemLimitPercent must be between 50 and 95, got %d" $percent) -}}
{{- end -}}
{{- $n := atoi (regexReplaceAll "^([0-9]+).*$" $q "${1}") -}}
{{- $unit := regexReplaceAll "^[0-9]+" $q "" -}}
{{- $mult := get (dict "" 1 "Ki" 1024 "Mi" 1048576 "Gi" 1073741824 "Ti" 1099511627776 "k" 1000 "M" 1000000 "G" 1000000000 "T" 1000000000000) $unit -}}
{{- div (mul $n $mult $percent) 100 -}}
{{- end -}}
{{- end -}}

{{/*
kube-dc.memoryLimitPositive renders "true" when a memory quantity is strictly
positive. "0", "0Gi", "0.0" or a negative value is not a limit: the kubelet
treats a zero memory limit as none.
*/}}
{{- define "kube-dc.memoryLimitPositive" -}}
{{- $q := ternary "" (toString .) (kindIs "invalid" .) | trim -}}
{{- if and $q (not (hasPrefix "-" $q)) (not (regexMatch "^[+]?0*([.]0*)?([a-zA-Z]+)?$" $q)) -}}
true
{{- end -}}
{{- end -}}

{{- /* The non-secret Fleet baseline of Platform settings -> Integrations
(docs/prd/integrations-settings.md, ui/backend/services/integrations/fleet.js).
Secrets stay in the Secrets it names. */}}
{{- define "kube-dc.integrations.fleet" -}}
{{- $gh := .Values.githubApp | default dict -}}
{{- $ghw := $gh.webhook | default dict -}}
{{- $ghb := $gh.builds | default dict -}}
{{- $mcp := .Values.backend.mcp | default dict -}}
{{- $worker := .Values.backend.worker | default dict -}}
{{- $int := .Values.integrations | default dict -}}
{{- $backend := include "kube-dc.backend.fullname" . -}}
{{- /* A numeric appId from a values file is a float to Helm: print it whole. */ -}}
{{- $appId := "" -}}
{{- if kindIs "float64" $gh.appId }}{{ $appId = printf "%.0f" $gh.appId }}{{ else if $gh.appId }}{{ $appId = toString $gh.appId }}{{ end -}}
{{- $doc := dict
  "consoleOverrides" (eq (include "kube-dc.integrations.consoleOverrides" .) "true")
  "namespace" .Release.Namespace
  "backendURL" (ternary (printf "https://%s" .Values.backend.gateway.hostname) "" (not (empty .Values.backend.gateway.hostname)))
  "consoleURL" (ternary (printf "https://%s" .Values.frontend.gateway.hostname) "" (not (empty .Values.frontend.gateway.hostname)))
  "adminURL" (ternary (printf "https://%s" (include "kube-dc.adminHost" .)) "" (not (empty (include "kube-dc.adminHost" .))))
  "lokiNamespace" ($int.lokiNamespace | default "monitoring")
  "worker" (dict "enabled" ($worker.enabled | default false))
  "deployments" (dict "mcp" (printf "%s-mcp" $backend) "worker" (printf "%s-worker" $backend))
  "mcpPodName" (printf "%s-mcp" (include "kube-dc.backend.name" .))
  "github" (dict
    "enabled" ($gh.enabled | default false)
    "appId" $appId
    "slug" ($gh.slug | default "")
    "clientId" ($gh.clientId | default "")
    "secretName" ($gh.secretName | default "github-app")
    "privateKeyKey" ($gh.privateKeyKey | default "private-key.pem")
    "clientSecretName" ($gh.clientSecretName | default "")
    "clientSecretKey" ($gh.clientSecretKey | default "client-secret")
    "webhook" (dict "enabled" (and ($gh.enabled | default false) ($ghw.enabled | default false)) "receiver" (include "kube-dc.github.webhookReceiver" . | eq "true") "secretName" ($ghw.secretName | default "") "secretKey" ($ghw.secretKey | default "webhook-secret"))
    "builds" (dict "enabled" (and ($gh.enabled | default false) ($ghb.enabled | default false)) "image" (not (empty $ghb.image))))
  "mcp" (dict
    "enabled" ($mcp.enabled | default false)
    "publicURL" (ternary (include "kube-dc.mcp.publicURL" .) "" ($mcp.enabled | default false))
    "replicas" (int ($mcp.replicaCount | default 0))
    "trustedRedirectHosts" ($mcp.trustedRedirectHosts | default list)
    "cimdClientDomains" ($mcp.cimdClientDomains | default list)
    "preregisteredApps" ($mcp.preregisteredApps | default list)
    "enforceReadOnly" ($mcp.enforceReadOnly | default false)) -}}
{{- toJson $doc -}}
{{- end }}

{{- /* Whether Fleet configures the App's webhook (its secret is mounted). */}}
{{- define "kube-dc.github.fleetWebhook" -}}
{{- $gh := .Values.githubApp | default dict -}}
{{- if and $gh.enabled ($gh.webhook | default dict).enabled }}true{{ else }}false{{ end -}}
{{- end }}

{{- /* Whether the console may set the GitHub App and the MCP lists
(integrations.consoleOverrides, default on). */}}
{{- define "kube-dc.integrations.consoleOverrides" -}}
{{- $int := .Values.integrations | default dict -}}
{{- if ne (toString $int.consoleOverrides) "false" }}true{{ else }}false{{ end -}}
{{- end }}

{{- /* Whether the manager runs the GitHub webhook receiver: for Fleet's App
with its webhook, and whenever the console may connect an App (the manager
then reads the secret from Secret integrations-settings). */}}
{{- define "kube-dc.github.webhookReceiver" -}}
{{- if or (eq (include "kube-dc.github.fleetWebhook" .) "true") (and (eq (include "kube-dc.integrations.consoleOverrides" .) "true") .Values.backend.gateway.hostname) }}true{{ else }}false{{ end -}}
{{- end }}

{{- /* Whether the GitHub endpoints of the backend worker are offered to the
API and MCP pods: for Fleet's App, or one the console may connect. */}}
{{- define "kube-dc.github.workerEndpoints" -}}
{{- $worker := .Values.backend.worker | default dict -}}
{{- if and $worker.enabled (or (.Values.githubApp | default dict).enabled (eq (include "kube-dc.integrations.consoleOverrides" .) "true")) }}true{{ else }}false{{ end -}}
{{- end }}

{{- /* The admin console's host: adminFrontend.gateway.hostname, else
admin.<domain> beside the console (ui runtime config, integrations). */}}
{{- define "kube-dc.adminHost" -}}
{{- if .Values.adminFrontend.gateway.hostname -}}
{{- .Values.adminFrontend.gateway.hostname -}}
{{- else if .Values.frontend.gateway.hostname -}}
{{- printf "admin.%s" (trimPrefix "console." .Values.frontend.gateway.hostname) -}}
{{- end -}}
{{- end }}

{{- /*
kube-dc.apps.serviceAccountName -- the Application API controller's service
account (docs/prd/application-crd.md, slice 2).
*/ -}}
{{- define "kube-dc.apps.serviceAccountName" -}}
{{- printf "%s-apps-controller" (include "kube-dc.manager.fullname" . | trunc 47 | trimSuffix "-") }}
{{- end }}

{{- /*
kube-dc.apps.namespace -- the controller's own namespace (apps.namespace). Not
the release namespace and no platform or exempt namespace: the platform's
policies exempt ServiceAccounts there by namespace prefix, and this account
must meet every tenant policy, with only the allowances made for it by name.
*/ -}}
{{- define "kube-dc.apps.namespace" -}}
{{- $ns := toString (.Values.apps.namespace | default "") -}}
{{- if not (regexMatch "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$" $ns) -}}
{{- fail (printf "apps.namespace %q is not a namespace name" $ns) -}}
{{- end -}}
{{- if gt (len $ns) 63 -}}{{- fail "apps.namespace is longer than 63" -}}{{- end -}}
{{- $platform := list .Release.Namespace "kube-dc" "default" "kube-system" "kube-public" "kube-node-lease" "kubevirt" "kamaji-system" "capi-system" "capk-system" "capcs-system" "capi-k3s-bootstrap-system" "capi-k3s-control-plane-system" "capi-kubeadm-bootstrap-system" "capi-kubeadm-control-plane-system" "cnpg-system" "mariadb-system" "hnc-system" "cert-manager" "flux-system" -}}
{{- if or (has $ns $platform) (has $ns (include "kube-dc.managedServices.exemptNamespaces" . | fromJsonArray)) -}}
{{- fail (printf "apps.namespace %q is a platform namespace; the app controller needs a namespace of its own" $ns) -}}
{{- end -}}
{{- $ns -}}
{{- end }}

{{- /*
kube-dc.apps.projectRole -- the ClusterRole bound in every project, named for
the account's namespace too: a changed apps.namespace makes Helm delete the
old role, so a binding still naming the old account (a project whose sync is
behind) grants nothing, whoever later owns a namespace of the old name.
*/ -}}
{{- define "kube-dc.apps.projectRole" -}}
{{- printf "%s-project-%s" (include "kube-dc.apps.serviceAccountName" .) (include "kube-dc.apps.namespace" .) -}}
{{- end }}

{{- /*
kube-dc.apps.username -- the controller's ServiceAccount username.
*/ -}}
{{- define "kube-dc.apps.username" -}}
{{- printf "system:serviceaccount:%s:%s" (include "kube-dc.apps.namespace" .) (include "kube-dc.apps.serviceAccountName" .) -}}
{{- end }}

{{/*
Managed SSH auto-enable (docs/prd/vm-ssh-on-by-default.md §5): the first
condition that does not hold, or nothing.
*/}}
{{- define "kube-dc.vmSSH.unmetCondition" -}}
{{- $autoscaling := .Values.backend.autoscaling | default dict -}}
{{- $apiReplicas := ternary (int $autoscaling.maxReplicas) (int .Values.backend.replicaCount) ($autoscaling.enabled | default false) | max 1 -}}
{{- if not (.Values.manager.openBao | default dict).enabled -}}manager.openBao.enabled is off
{{- else if not (.Values.backend.consoleApi | default dict).enabled -}}backend.consoleApi.enabled is off
{{- else if not (.Values.manager.webhook | default dict).enabled -}}manager.webhook.enabled is off
{{- else if or (gt $apiReplicas 1) $autoscaling.enabled -}}the backend API needs one replica without autoscaling
{{- else if not (.Values.backend.gateway | default dict).hostname -}}backend.gateway.hostname is empty
{{- end -}}
{{- end }}

{{/*
"true" when managed SSH is on, else empty. Unset (or "auto") turns it on only
when every condition holds; an explicit true is checked, and fails loudly, in
backend-deployment.yaml; false is off.
*/}}
{{- define "kube-dc.vmSSH.enabled" -}}
{{- $set := include "kube-dc.vmSSH.enabledSetting" . -}}
{{- if eq $set "auto" -}}
{{- if not (include "kube-dc.vmSSH.unmetCondition" .) -}}true{{- end -}}
{{- else if eq $set "true" -}}true
{{- end -}}
{{- end }}

{{/*
Resolve the generated enrollment endpoint after all site patches have
applied. Keep explicit origins subject to the existing admission checks.
*/}}
{{- define "kube-dc.vmSSH.enrollmentOrigin" -}}
{{- $ssh := .Values.backend.vmSSH | default dict -}}
{{- if $ssh.ephemeralCreateOrigin -}}
{{- $ssh.ephemeralCreateOrigin -}}
{{- else if and $ssh.autoEnrollment (include "kube-dc.vmSSH.enabled" .) -}}
{{- printf "https://%s" .Values.backend.gateway.hostname -}}
{{- end -}}
{{- end }}

{{- /* backend.vmSSH.enabled as auto, true or false. */ -}}
{{- define "kube-dc.vmSSH.enabledSetting" -}}
{{- $ssh := .Values.backend.vmSSH | default dict -}}
{{- $set := "auto" -}}
{{- if and (hasKey $ssh "enabled") (not (kindIs "invalid" $ssh.enabled)) (ne (toString $ssh.enabled) "") -}}
{{- $set = toString $ssh.enabled -}}
{{- end -}}
{{- if not (has $set (list "auto" "true" "false")) -}}
{{- fail "backend.vmSSH.enabled must be true, false, or unset for auto" -}}
{{- end -}}
{{- $set -}}
{{- end }}

{{/*
Managed SSH Organization scope: "all" or a JSON list (VMSSH_ORGANIZATION_SCOPE).
The deprecated pilotOrganizations, when non-empty, is the list.
*/}}
{{- define "kube-dc.vmSSH.organizationScope" -}}
{{- $ssh := .Values.backend.vmSSH | default dict -}}
{{- $pilots := $ssh.pilotOrganizations | default list -}}
{{- $orgs := $ssh.organizations -}}
{{- $list := list -}}
{{- if $pilots -}}
{{- if and (kindIs "slice" $orgs) (not (deepEqual $orgs $pilots)) -}}
{{- fail "set backend.vmSSH.organizations or the deprecated pilotOrganizations, not both" -}}
{{- end -}}
{{- $list = $pilots -}}
{{- else if or (kindIs "invalid" $orgs) (eq (toString $orgs) "") (eq (toString $orgs) "all") -}}
{{- $list = "all" -}}
{{- else if kindIs "slice" $orgs -}}
{{- $list = $orgs -}}
{{- else -}}
{{- fail "backend.vmSSH.organizations must be all or a list of Organization names" -}}
{{- end -}}
{{- if kindIs "string" $list -}}all
{{- else -}}
{{- range $list -}}
{{- if or (not (kindIs "string" .)) (not (regexMatch "^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$" (toString .))) (has . (list "master" "sso")) -}}
{{- fail "backend.vmSSH.organizations requires tenant Organization names" -}}
{{- end -}}
{{- end -}}
{{- toJson $list -}}
{{- end -}}
{{- end }}

{{- /* Bind pilot release to the exact CEL shipped with this manager. */ -}}
{{- define "kube-dc.vmSSH.pilotAdmissionDigests" -}}
{{- $digests := dict -}}
{{- range $file := list "vap-protect-vm-ssh-access.yaml" "vap-vm-ssh-launcher.yaml" "vap-vm-ssh-provision.yaml" "vap-vm-ssh-adoption-operation.yaml" "vap-vm-ssh-persistent-root.yaml" "vap-vm-ssh-project-catalog.yaml" -}}
  {{- $rendered := include (printf "%s/%s" $.Template.BasePath $file) $ | trim -}}
  {{- range $document := splitList "\n---\n" $rendered -}}
    {{- $policy := fromYaml $document -}}
    {{- if eq (get $policy "kind") "ValidatingAdmissionPolicy" -}}
      {{- $parts := list -}}
      {{- range $policy.spec.variables -}}
        {{- $parts = append $parts (list "variable" .name (trim .expression)) -}}
      {{- end -}}
      {{- range $policy.spec.matchConditions -}}
        {{- $parts = append $parts (list "condition" .name (trim .expression)) -}}
      {{- end -}}
      {{- range $policy.spec.validations -}}
        {{- $parts = append $parts (list "validation" (trim .expression)) -}}
      {{- end -}}
      {{- $_ := set $digests $policy.metadata.name (sha256sum (mustToJson $parts)) -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- mustToJson $digests -}}
{{- end }}
{{/*
Namespace incarnations pinned by protected root approvals. Admission uses these
exact pins for older Projects that predate the namespace creation stamp.
*/}}
{{- define "kube-dc.vmSSHRootNamespacePins" -}}
{{- $pins := dict -}}
{{- $ssh := .Values.backend.vmSSH | default dict -}}
{{- range $root := $ssh.persistentCreateRoots -}}
  {{- $project := dig "qualification" "project" (dict) $root -}}
  {{- $namespace := dig "snapshot" "namespace" "" $project -}}
  {{- $uid := dig "snapshot" "namespaceUID" "" $project -}}
  {{- if and $namespace $uid $project.organization $project.name $project.uid -}}
    {{- $pin := dict "namespaceUID" $uid "organization" $project.organization "project" $project.name "projectUID" $project.uid -}}
    {{- if and (hasKey $pins $namespace) (not (deepEqual (get $pins $namespace) $pin)) -}}
      {{- fail "persistent VM SSH roots disagree about the Project namespace incarnation" -}}
    {{- end -}}
    {{- $_ := set $pins $namespace $pin -}}
  {{- end -}}
{{- end -}}
{{- toJson $pins -}}
{{- end -}}
{{- define "kube-dc.snapshotControllerUsername" -}}
{{- $catalog := .Values.osImages | default dict -}}
{{- $managed := ((.Values.backend | default dict).vmSSH | default dict) -}}
{{- $catalog.snapshotControllerUsername | default $managed.persistentSnapshotControllerUsername | default "system:serviceaccount:kube-system:rke2-snapshot-controller" -}}
{{- end -}}

{{/*
Project image catalog mode (docs/prd/vm-ssh-project-image-catalog-contract.md
§5): off, shadow, dynamic or paused. An unquoted YAML off is false, which
default turns into "off".
*/}}
{{- define "kube-dc.vmSSH.catalogMode" -}}
{{- $ssh := .Values.backend.vmSSH | default dict -}}
{{- /* A generated catalog must not extend namespace attestation if the
      site disabled managed SSH. Preserve explicitly configured older sites. */ -}}
{{- if and $ssh.autoEnrollment (not (include "kube-dc.vmSSH.enabled" .)) -}}
off
{{- else -}}
{{- ($ssh.projectCatalog | default dict).mode | default "off" | toString -}}
{{- end -}}
{{- end }}
{{/*
The managed SSH candidate collection mode (backend.vmSSH.candidateCollection).
Unset, null or empty is the default, report. Unquoted YAML off and on are booleans:
false is off and true is on.
*/}}
{{- define "kube-dc.vmSSH.candidateCollectionMode" -}}
{{- $collection := (.Values.backend.vmSSH | default dict).candidateCollection | default dict -}}
{{- $mode := get $collection "mode" -}}
{{- if or (kindIs "invalid" $mode) (eq (toString $mode) "") -}}report
{{- else if kindIs "bool" $mode -}}{{ ternary "on" "off" $mode }}
{{- else -}}{{ $mode | toString }}
{{- end -}}
{{- end }}
{{/*
The identities namespace teardown deletes VM SSH records with. One list for
every policy, so they cannot drift (contract §5).
*/}}
{{- define "kube-dc.vmSSH.teardownIdentities" -}}
['system:serviceaccount:kube-system:namespace-controller', {{ include "kube-dc.vmSSH.gcIdentities" . }}]
{{- end }}
{{/* Only these identities remove the orphan finalizer after an approved delete. */}}
{{- define "kube-dc.vmSSH.gcIdentities" -}}
'system:serviceaccount:kube-system:generic-garbage-collector', 'system:kube-controller-manager'
{{- end }}
{{/*
The strict manager identity test of the namespace attestation policy.
*/}}
{{- define "kube-dc.vmSSH.managerIdentity" -}}
request.userInfo.username == {{ printf "system:serviceaccount:%s:%s" .Release.Namespace (include "kube-dc.manager.serviceAccountName" .) | quote }} &&
has(request.userInfo.uid) && request.userInfo.uid != '' &&
has(request.userInfo.groups) && 'system:serviceaccounts' in request.userInfo.groups &&
{{ printf "system:serviceaccounts:%s" .Release.Namespace | quote }} in request.userInfo.groups
{{- end }}
{{/*
The same test for the backend service account.
*/}}
{{- define "kube-dc.vmSSH.backendIdentity" -}}
request.userInfo.username == {{ printf "system:serviceaccount:%s:%s" .Release.Namespace (include "kube-dc.backend.serviceAccountName" .) | quote }} &&
has(request.userInfo.uid) && request.userInfo.uid != '' &&
has(request.userInfo.groups) && 'system:serviceaccounts' in request.userInfo.groups &&
{{ printf "system:serviceaccounts:%s" .Release.Namespace | quote }} in request.userInfo.groups
{{- end }}

{{- define "kube-dc.projectCIDRReserved" -}}
{{- $reserved := join "," .reserved -}}
{{- $endpoints := join "," .reservedPlatformEndpoints -}}
{{- join "," (compact (list $reserved $endpoints)) -}}
{{- end -}}

{{- define "kube-dc.controllerMetrics.secret" -}}
{{- printf "%s-tls" (. | trunc 59 | trimSuffix "-") -}}
{{- end -}}

{{- define "kube-dc.controllerMetrics.certificate" -}}
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: {{ include "kube-dc.controllerMetrics.secret" .service }}
  namespace: {{ .namespace }}
spec:
  secretName: {{ include "kube-dc.controllerMetrics.secret" .service }}
  issuerRef:
    name: {{ required "controllerMetricsTLS.clusterIssuer is required" .root.Values.controllerMetricsTLS.clusterIssuer }}
    kind: ClusterIssuer
  dnsNames: [{{ printf "%s.%s.svc" .service .namespace | quote }}]
  usages: [server auth]
  privateKey:
    rotationPolicy: Always
{{- end -}}

{{- define "kube-dc.controllerMetrics.auth" -}}
followRedirects: false
authorization:
  type: Bearer
  credentials:
    name: {{ required "controllerMetricsTLS.credentialSecret is required" .root.Values.controllerMetricsTLS.credentialSecret }}
    key: token
tlsConfig:
  ca:
    secret:
      name: {{ .root.Values.controllerMetricsTLS.credentialSecret }}
      key: ca.crt
  serverName: {{ printf "%s.%s.svc" .service .namespace | quote }}
{{- end -}}

{{- define "kube-dc.controllerMetrics.mount" -}}
- name: controller-metrics-tls
  mountPath: /tmp/k8s-metrics-server/serving-certs
  readOnly: true
{{- end -}}

{{- define "kube-dc.controllerMetrics.volume" -}}
- name: controller-metrics-tls
  secret:
    secretName: {{ include "kube-dc.controllerMetrics.secret" . }}
    items:
    - {key: tls.crt, path: tls.crt}
    - {key: tls.key, path: tls.key}
{{- end -}}

{{/*
VPN access (docs/prd/vpn-access-implementation.md section 8): vpn.enabled as
auto, true or false.
*/}}
{{- define "kube-dc.vpn.enabledSetting" -}}
{{- $vpn := .Values.vpn | default dict -}}
{{- $set := "auto" -}}
{{- if and (hasKey $vpn "enabled") (not (kindIs "invalid" $vpn.enabled)) (ne (toString $vpn.enabled) "") -}}
{{- $set = toString $vpn.enabled -}}
{{- end -}}
{{- if not (has $set (list "auto" "true" "false")) -}}
{{- fail "vpn.enabled must be true, false, or unset for auto" -}}
{{- end -}}
{{- $set -}}
{{- end }}

{{/*
VPN automatic mode: the first condition that does not hold, or nothing. VPN
uses managed SSH's access runtime (membership, journal, OpenBao, the access
sidecar), and the gateway must know the installation's Service range.
*/}}
{{- define "kube-dc.vpn.unmetCondition" -}}
{{- if not (include "kube-dc.vmSSH.enabled" .) -}}managed SSH (backend.vmSSH) is off
{{- else if not ((.Values.vpn | default dict).serviceCIDR) -}}vpn.serviceCIDR is empty
{{- end -}}
{{- end }}

{{/*
"true" when VPN access is on, else empty. Automatic mode turns it on only when
every condition holds and never fails the render; an explicit true with an
unmet condition fails it.
*/}}
{{- define "kube-dc.vpn.enabled" -}}
{{- $set := include "kube-dc.vpn.enabledSetting" . -}}
{{- $unmet := include "kube-dc.vpn.unmetCondition" . -}}
{{- if eq $set "true" -}}
{{- if $unmet -}}
{{- fail (printf "vpn.enabled=true but %s" $unmet) -}}
{{- end -}}
true
{{- else if and (eq $set "auto") (not $unmet) -}}true
{{- end -}}
{{- end }}

{{/* Private DNS destinations are opt-in per Organization. The manager and API
     also check live Kube-OVN subnets before accepting a new address. */}}
{{- define "kube-dc.vpn.privateDNSExclusions" -}}
{{- $v := .Values.vpn -}}
{{- if not (and (kindIs "slice" $v.privateDNSOrganizations) (kindIs "slice" $v.privateDNSExcludedCIDRs)) -}}
{{- fail "vpn.privateDNSOrganizations and vpn.privateDNSExcludedCIDRs must be lists" -}}
{{- end -}}
{{- range $v.privateDNSOrganizations -}}
{{- if or (not (kindIs "string" .)) (gt (len .) 63) (not (regexMatch "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$" .)) -}}
{{- fail "vpn.privateDNSOrganizations requires exact Organization names" -}}
{{- end -}}
{{- end -}}
{{- if and $v.privateDNSOrganizations (not (compact $v.privateDNSExcludedCIDRs)) -}}
{{- fail "set vpn.privateDNSExcludedCIDRs to protect node and infrastructure addresses" -}}
{{- end -}}
{{- $cidrs := concat $v.privateDNSExcludedCIDRs (list $v.clientPool $v.linkPool $v.serviceCIDR) | compact | uniq -}}
{{- if $v.privateDNSOrganizations -}}
{{- $octet := "(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])" -}}
{{- range $cidrs -}}
{{- if or (not (kindIs "string" .)) (not (regexMatch (printf "^%s([.]%s){3}/([0-9]|[12][0-9]|3[0-2])$" $octet $octet) .)) -}}
{{- fail "vpn.privateDNSExcludedCIDRs requires IPv4 network prefixes" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $cidrs | toJson -}}
{{- end -}}

{{/* A headless install has no console to proxy. Existing external listeners
     retain their own names and ownership on upgrades. */}}
{{- define "kube-dc.vpn.privateConsole" -}}
{{- $mode := .Values.vpn.privateConsole -}}
{{- if eq $mode "auto" -}}
{{- if and (include "kube-dc.vpn.enabled" .) (not .Values.vpn.consoleHosts) .Values.frontend.gateway.hostname .Values.backend.gateway.hostname .Values.manager.keycloakSecret.url -}}
enabled
{{- else -}}
disabled
{{- end -}}
{{- else if has $mode (list "disabled" "prepare" "enabled") -}}
{{- $mode -}}
{{- else -}}
{{- fail "vpn.privateConsole must be auto, disabled, prepare or enabled" -}}
{{- end -}}
{{- end -}}

{{/* One ordered set of names for the listener, manager and access sidecar. */}}
{{- define "kube-dc.vpn.consoleHosts" -}}
{{- $vpn := .Values.vpn -}}
{{- $hosts := $vpn.consoleHosts | default list -}}
{{- if ne (include "kube-dc.vpn.privateConsole" .) "disabled" -}}
{{- if $hosts }}{{ fail "vpn.privateConsole and externally managed vpn.consoleHosts are mutually exclusive" }}{{ end -}}
{{- $url := .Values.manager.keycloakSecret.url | default "" -}}
{{- if not (hasPrefix "https://" $url) }}{{ fail "vpn.privateConsole requires an HTTPS manager.keycloakSecret.url" }}{{ end -}}
{{- $hosts = list .Values.frontend.gateway.hostname (trimSuffix "/" (trimPrefix "https://" $url)) .Values.backend.gateway.hostname -}}
{{- end -}}
{{- if $hosts -}}
{{- if or (not (kindIs "slice" $hosts)) (ne (len $hosts) 3) (ne (len (uniq $hosts)) 3) -}}
{{- fail "vpn.consoleHosts requires three distinct tenant console, login and API hosts" -}}
{{- end -}}
{{- $label := "[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?" -}}
{{- range $hosts -}}
{{- if or (not (kindIs "string" .)) (gt (len .) 253) (not (regexMatch (printf "^%s([.]%s)+$" $label $label) .)) (regexMatch "(^[0-9.]+$|[.](local|svc)$)" .) (eq . (include "kube-dc.adminHost" $)) -}}
{{- fail "VPN console requires exact tenant console, login and API hostnames without ports or paths" -}}
{{- end -}}
{{- end -}}
{{- join "," $hosts -}}
{{- end -}}
{{- end -}}

{{/* VPN Organization scope: "all" or a JSON list (VPN_ORGANIZATION_SCOPE). */}}
{{- define "kube-dc.vpn.organizationScope" -}}
{{- $orgs := (.Values.vpn | default dict).organizations -}}
{{- if or (kindIs "invalid" $orgs) (eq (toString $orgs) "") (eq (toString $orgs) "all") -}}all
{{- else if kindIs "slice" $orgs -}}
{{- range $orgs -}}
{{- if or (not (kindIs "string" .)) (not (regexMatch "^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$" (toString .))) (has . (list "master" "sso")) -}}
{{- fail "vpn.organizations requires tenant Organization names" -}}
{{- end -}}
{{- end -}}
{{- toJson $orgs -}}
{{- else -}}
{{- fail "vpn.organizations must be all or a list of Organization names" -}}
{{- end -}}
{{- end }}

{{/*
Checks the vpn values when VPN is on. Rendered by vpn-namespace.yaml so a bad
value fails the render instead of reaching the manager.
*/}}
{{- /* vpn.sleepAfter as the manager reads it: hours or minutes such as 720h,
or 0 for no sleep. A bare 0 is kept (default would drop it). */ -}}
{{- define "kube-dc.vpn.sleepAfter" -}}
{{- if hasKey .Values.vpn "sleepAfter" -}}
{{- toString .Values.vpn.sleepAfter -}}
{{- else -}}
720h
{{- end -}}
{{- end -}}

{{- define "kube-dc.vpn.validate" -}}
{{- $vpn := .Values.vpn -}}
{{- $cidr := "^([0-9]{1,3}\\.){3}[0-9]{1,3}/([0-9]|[12][0-9]|3[0-2])$" -}}
{{- $dns := "^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$" -}}
{{- if not (regexMatch $dns ($vpn.namespace | default "")) -}}
{{- fail "vpn.namespace must be a DNS label" -}}
{{- end -}}
{{- range $key := list "linkPool" "clientPool" "serviceCIDR" -}}
{{- if not (regexMatch $cidr (toString (index $vpn $key))) -}}
{{- fail (printf "vpn.%s must be an IPv4 CIDR when VPN is on" $key) -}}
{{- end -}}
{{- end -}}
{{- if or (eq $vpn.linkPool $vpn.clientPool) (eq $vpn.linkPool $vpn.serviceCIDR) (eq $vpn.clientPool $vpn.serviceCIDR) -}}
{{- fail "vpn.linkPool, vpn.clientPool and vpn.serviceCIDR must differ" -}}
{{- end -}}
{{- $engines := $vpn.engines | default list -}}
{{- if not $engines -}}
{{- fail "vpn.engines needs at least one engine" -}}
{{- end -}}
{{- range $engines -}}
{{- if not (has . (list "wireguard" "openvpn")) -}}
{{- fail "vpn.engines accepts wireguard and openvpn" -}}
{{- end -}}
{{- end -}}
{{- range ($vpn.sharedEngines | default list) -}}
{{- if not (has . $engines) -}}
{{- fail "vpn.sharedEngines must be a subset of vpn.engines" -}}
{{- end -}}
{{- end -}}
{{- $sleepAfter := include "kube-dc.vpn.sleepAfter" . -}}
{{- if not (regexMatch "^(0|[0-9]{1,6}(h|m))$" $sleepAfter) -}}
{{- fail "vpn.sleepAfter must be hours or minutes such as 720h, or 0 for no sleep" -}}
{{- end -}}
{{- $sleepMinutes := atoi (trimSuffix "m" $sleepAfter) -}}
{{- if and (hasSuffix "m" $sleepAfter) (gt $sleepMinutes 0) (lt $sleepMinutes 10) -}}
{{- fail "vpn.sleepAfter must be at least 10m" -}}
{{- end -}}
{{- $shared := $vpn.shared | default dict -}}
{{- if not (regexMatch "^[0-9]{1,5}-[0-9]{1,5}$" (toString $shared.portRange)) -}}
{{- fail "vpn.shared.portRange must be first-last" -}}
{{- end -}}
{{- $ports := splitList "-" (toString $shared.portRange) -}}
{{- if or (lt (atoi (first $ports)) 1024) (gt (atoi (last $ports)) 65535) (gt (atoi (first $ports)) (atoi (last $ports))) -}}
{{- fail "vpn.shared.portRange must lie within 1024-65535, first not above last" -}}
{{- end -}}
{{- if and $shared.edgeProject (not (regexMatch "^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?/[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$" (toString $shared.edgeProject))) -}}
{{- fail "vpn.shared.edgeProject must be <organization>/<project>" -}}
{{- end -}}
{{- $limits := $vpn.limits | default dict -}}
{{- range $key := list "gatewaysPerOrganization" "attachmentsPerGateway" "sharedDevicesPerOrganization" -}}
{{- $v := index $limits $key -}}
{{- if not (regexMatch "^[0-9]{1,4}$" (toString $v)) -}}
{{- fail (printf "vpn.limits.%s must be a whole number below 10000" $key) -}}
{{- end -}}
{{- if lt (atoi (toString $v)) 1 -}}
{{- fail (printf "vpn.limits.%s must be at least 1" $key) -}}
{{- end -}}
{{- end -}}
{{- /* A peer set names each peer's Projects; 16 keeps the largest one well under
the API server's object size limit (VPNPeerSet in vpnaccess_types.go). */ -}}
{{- if gt (atoi (toString $limits.attachmentsPerGateway)) 16 -}}
{{- fail "vpn.limits.attachmentsPerGateway must be at most 16" -}}
{{- end -}}
{{- $_ := include "kube-dc.vpn.organizationScope" $ -}}
{{- end }}

{{/* Permit controller retirement of old ReplicaSets and metadata-only
garbage collection of legacy workload parents. Never exempt pod creation. */}}
{{- define "kube-dc.legacyWorkloadMaintenance" -}}
matchConditions:
  - name: retire-unchanged-legacy-workload
    expression: |-
      !(request.operation == 'UPDATE' &&
        ((request.resource.group == 'apps' && request.resource.resource == 'replicasets' &&
          request.userInfo.username in ['system:serviceaccount:kube-system:deployment-controller','system:kube-controller-manager'] &&
          object.spec.template == oldObject.spec.template && object.spec.replicas <= oldObject.spec.replicas) ||
         (request.userInfo.username in {{ include "kube-dc.vmSSH.teardownIdentities" . }} &&
          object.spec == oldObject.spec &&
          object.metadata.?labels.orValue({}) == oldObject.metadata.?labels.orValue({}) &&
          object.metadata.?annotations.orValue({}) == oldObject.metadata.?annotations.orValue({}))))
{{- end }}

{{/* Ephemeral containers are append-only. Check all additions independently
of the controller that originally created the regular containers. */}}
{{- define "kube-dc.tenantContainers" }}
    - name: containers
      expression: |-
        request.operation == 'UPDATE' && request.subResource == 'ephemeralcontainers' ?
          object.spec.?ephemeralContainers.orValue([]).filter(c,
            !oldObject.spec.?ephemeralContainers.orValue([]).exists(old, old.name == c.name)) :
          (object.spec.containers + object.spec.?initContainers.orValue([]) +
           object.spec.?ephemeralContainers.orValue([]))
{{- end }}

{{/* The client-only renderer has API groups, a discovered server has kinds. */}}
{{- define "kube-dc.requireKyvernoMutation" -}}
{{- if and (.Capabilities.APIVersions.Has "v1/ServiceAccount") (not (.Capabilities.APIVersions.Has "policies.kyverno.io/v1/MutatingPolicy")) -}}
{{- fail "tenant security requires the Kyverno policies.kyverno.io/v1 MutatingPolicy API before activation" -}}
{{- end -}}
{{- end -}}

{{- define "kube-dc.k8manager.image" -}}
{{ .Values.k8Manager.image.repository }}:{{ .Values.k8Manager.image.tag }}{{ with .Values.k8Manager.image.digest }}@{{ . }}{{ end }}
{{- end }}

{{- /*
kube-dc.cnpgPrimaryLease.instanceUpdateCEL -- CEL: the per-instance account of
a CloudNativePG Cluster renews, takes over or releases that Cluster's primary
Lease (CNPG 1.30 and later): the Lease the operator created, named after the
Cluster, labelled with it and controlled by it; the requester is the account
named after the Cluster in the same namespace; nothing changes but the Lease's
spec and, from CNPG 1.31, the annotation cnpg.io/position. In that annotation the
primary publishes its WAL position with every claim, renewal and release, and a
replica waits for it before it promotes, so it may be written but never removed.
Everything is read from the stored object. Shared by
protect-platform-leases-in-projects and protect-managed-services-in-projects,
which both match the Lease and must agree.
*/ -}}
{{- define "kube-dc.cnpgPrimaryLease.instanceUpdateCEL" -}}
request.operation == 'UPDATE' && request.resource.group == 'coordination.k8s.io' && request.resource.resource == 'leases' &&
oldObject.metadata.?labels.orValue({})[?'cnpg.io/cluster'].orValue('') == oldObject.metadata.name &&
request.userInfo.username == 'system:serviceaccount:' + request.namespace + ':' + oldObject.metadata.name &&
oldObject.metadata.?ownerReferences.orValue([]).exists(o, o.?controller.orValue(false) &&
  o.apiVersion.startsWith('postgresql.cnpg.io/') && o.kind == 'Cluster' && o.name == oldObject.metadata.name) &&
object.metadata.?labels.orValue({}) == oldObject.metadata.?labels.orValue({}) &&
object.metadata.?annotations.orValue({}).all(k, k == 'cnpg.io/position' ||
  (k in oldObject.metadata.?annotations.orValue({}) && object.metadata.annotations[k] == oldObject.metadata.annotations[k])) &&
oldObject.metadata.?annotations.orValue({}).all(k, k in object.metadata.?annotations.orValue({})) &&
object.metadata.?ownerReferences.orValue([]) == oldObject.metadata.?ownerReferences.orValue([]) &&
object.metadata.?finalizers.orValue([]) == oldObject.metadata.?finalizers.orValue([])
{{- end }}

{{- /* Push webhooks for source.git Applications (apps.gitSources.webhook):
"true" when the apps controller serves them, else empty. */ -}}
{{- define "kube-dc.apps.gitWebhook" -}}
{{- $gs := .Values.apps.gitSources | default dict -}}
{{- $hook := $gs.webhook | default dict -}}
{{- if not (or (kindIs "invalid" $hook.enabled) (kindIs "bool" $hook.enabled)) -}}{{- fail "apps.gitSources.webhook.enabled requires a boolean" -}}{{- end -}}
{{- if and .Values.apps.enabled $gs.enabled $hook.enabled -}}true{{- end -}}
{{- end -}}

{{- define "kube-dc.apps.gitWebhookPort" -}}
{{- $p := int (((.Values.apps.gitSources | default dict).webhook | default dict).port | default 9446) -}}
{{- if or (lt $p 1024) (gt $p 65535) -}}{{- fail "apps.gitSources.webhook.port is 1024 to 65535" -}}{{- end -}}
{{- $p -}}
{{- end -}}

{{- define "kube-dc.apps.gitWebhookService" -}}
{{- printf "%s-git-webhook" (include "kube-dc.apps.serviceAccountName" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- /* kube-dc.keycloakAdminUrl checks an optional address inside the cluster for
Keycloak admin calls and returns it, or nothing when it is absent.
Call it with (dict "value" <the value> "name" "<its path in values>").

Absent is: not set, null, or the empty string. Anything else that is set must
be a string that matches the grammar below, or the render fails: false, 0, a
number or a map is a mistake in the values, and treating it as "not set" would
leave the admin calls on the public address without a word.

The grammar is one regular expression, the same text as
KeycloakAdminURLPattern in api/kube-dc.com/v1/keycloak_admin_url.go (the
manager) and as the pattern in ui/backend/util/keycloakAdminUrl.js (the
backend): https://, a lowercase DNS name or an IPv4 address, an optional port
1-65535, an optional plain path, an optional trailing slash, nothing else.
internal/chartcontract compares the three copies and runs the shared cases
(ui/backend/tests/fixtures/keycloak-admin-url-cases.json) through this
helper. The message never repeats the value: it may hold a password. */ -}}
{{- define "kube-dc.keycloakAdminUrl" -}}
{{- $value := .value -}}
{{- if not (kindIs "invalid" $value) -}}
{{- if not (kindIs "string" $value) -}}
{{- fail (printf "%s must be a string: an https:// address such as https://keycloak.keycloak.svc, or empty to leave it unset" .name) -}}
{{- end -}}
{{- if ne $value "" -}}
{{- if not (regexMatch `^https://(?:(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?|(?:(?:25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])\.){3}(?:25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9]))(?::(?:[1-9][0-9]{0,3}|[1-5][0-9]{4}|6[0-4][0-9]{3}|65[0-4][0-9]{2}|655[0-2][0-9]|6553[0-5]))?(?:/[A-Za-z0-9][A-Za-z0-9._~-]*)*/?$` $value) -}}
{{- fail (printf "%s must be an https:// URL: a lowercase DNS name or an IPv4 address, an optional port and an optional plain path, and nothing else (no credentials, query, fragment, %% or spaces; for example https://keycloak.keycloak.svc)" .name) -}}
{{- end -}}
{{- $value -}}
{{- end -}}
{{- end -}}
{{- end -}}
