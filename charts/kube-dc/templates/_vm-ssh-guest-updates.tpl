{{- define "kube-dc.vmSSH.guestUpdateMode" -}}
{{- $u := ((.Values.backend.vmSSH | default dict).guestUpdates | default dict) -}}
{{- $mode := get $u "mode" -}}
{{- if and (kindIs "bool" $mode) (not $mode) -}}
  {{- $mode = "off" -}}
{{- else if or (kindIs "invalid" $mode) (eq (toString $mode) "") -}}
  {{- $mode = "off" -}}
{{- end -}}
{{- if or (not (kindIs "string" $mode)) (not (has $mode (list "off" "report" "canary" "on"))) -}}
  {{- fail "backend.vmSSH.guestUpdates.mode must be off, report, canary or quoted on" -}}
{{- end -}}
{{- if and (hasKey $u "fluxSelection") (not (kindIs "bool" $u.fluxSelection)) -}}
  {{- fail "guestUpdates.fluxSelection must be boolean" -}}
{{- end -}}
{{- $mode -}}
{{- end -}}

{{- define "kube-dc.vmSSH.guestUpdateList" -}}
{{- if not (kindIs "slice" .) -}}{{ fail "guestUpdates expects a list of Organizations" }}{{- end -}}
{{- range $name := . -}}
  {{- if or (not (kindIs "string" $name)) (gt (len $name) 63) (not (regexMatch "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$" $name)) -}}
    {{- fail "guestUpdates contains an invalid Organization" -}}
  {{- end -}}
{{- end -}}
{{- if ne (len .) (len (uniq .)) -}}{{ fail "guestUpdates contains duplicate Organizations" }}{{- end -}}
{{- join "," . -}}
{{- end -}}

{{- define "kube-dc.vmSSH.guestUpdateEnv" -}}
{{- $mode := include "kube-dc.vmSSH.guestUpdateMode" . -}}
- name: VMSSH_GUEST_UPDATES_MODE
  value: {{ $mode | quote }}
{{- if has $mode (list "canary" "on") }}
{{- $u := .Values.backend.vmSSH.guestUpdates }}
{{- $b := get $u "bootstrap" | default dict }}
{{- $orgs := dig "canaryOrganizations" (list) $u }}
{{- $hops := dig "qgaOrganizations" (list) $b }}
{{- $canaries := include "kube-dc.vmSSH.guestUpdateList" $orgs }}
{{- $bootstrap := include "kube-dc.vmSSH.guestUpdateList" $hops }}
{{- if ne (eq $mode "canary") (ne $canaries "") }}
  {{- fail "guestUpdates.canaryOrganizations must be nonempty only in canary mode" }}
{{- end }}
{{- if eq $mode "canary" }}
  {{- range $name := $hops }}
    {{- if not (has $name $orgs) }}{{ fail "guestUpdates bootstrap must stay within the canary" }}{{ end }}
  {{- end }}
{{- end }}
{{- $max := dig "maxConcurrent" 5 $u | toString }}
{{- $hopMax := dig "maxConcurrent" 2 $b | toString }}
{{- range $n := list $max $hopMax }}
  {{- if or (not (regexMatch "^[1-9][0-9]{0,9}$" $n)) (gt (int64 $n) 2147483647) }}
    {{- fail "guestUpdates.maxConcurrent must be a positive integer" }}
  {{- end }}
{{- end }}
{{- $pin := dig "downgradeTo" "" $u }}
{{- if and (ne $pin "") (not (regexMatch "^[a-f0-9]{64}$" $pin)) }}
  {{- fail "guestUpdates.downgradeTo must be a SHA-256 digest" }}
{{- end }}
{{- $retry := dig "retry" (dict) $u }}
{{- if $retry }}
  {{- if or (ne (len $retry) 3) (not (regexMatch "^[A-Za-z0-9_-]{1,128}$" (get $retry "accessUID"))) (not (regexMatch "^[a-f0-9]{64}$" (get $retry "sha256"))) (not (regexMatch "^[a-f0-9]{32}$" (get $retry "attemptID"))) }}
    {{- fail "guestUpdates.retry must pin exactly one accessUID, sha256 and attemptID" }}
  {{- end }}
- name: VMSSH_GUEST_RETRY_ACCESS_UID
  value: {{ $retry.accessUID | quote }}
- name: VMSSH_GUEST_RETRY_SHA256
  value: {{ $retry.sha256 | quote }}
- name: VMSSH_GUEST_RETRY_ATTEMPT_ID
  value: {{ $retry.attemptID | quote }}
{{- end }}
{{- range $gate, $file := dict "SELECTION" "vap-protect-vm-ssh-image-selection.yaml" "PUBLISHER" "vap-vm-ssh-guest-update-authorities.yaml" }}
{{- $rendered := include (printf "%s/%s" $.Template.BasePath $file) $ | trim }}
{{- $policy := fromYaml (first (splitList "\n---\n" $rendered)) }}
{{- $parts := list }}
{{- range $policy.spec.variables }}
  {{- $parts = append $parts (list "variable" .name (trim .expression)) }}
{{- end }}
{{- range $policy.spec.matchConditions }}
  {{- $parts = append $parts (list "condition" .name (trim .expression)) }}
{{- end }}
{{- range $policy.spec.validations }}
  {{- $parts = append $parts (list "validation" (trim .expression)) }}
{{- end }}
- name: VMSSH_GUEST_{{ $gate }}_DIGEST
  value: {{ mustToJson $parts | sha256sum | quote }}
{{- end }}
- name: VMSSH_GUEST_CANARY_ORGANIZATIONS
  value: {{ $canaries | quote }}
- name: VMSSH_GUEST_MAX_CONCURRENT
  value: {{ $max | quote }}
- name: VMSSH_GUEST_DOWNGRADE_TO
  value: {{ $pin | quote }}
- name: VMSSH_GUEST_QGA_ORGANIZATIONS
  value: {{ $bootstrap | quote }}
- name: VMSSH_GUEST_QGA_MAX_CONCURRENT
  value: {{ $hopMax | quote }}
- name: VMSSH_GUEST_PACKAGE_CACHE_DIR
  value: "/var/cache/vm-ssh-guest/private"
{{- end }}
{{- end -}}
