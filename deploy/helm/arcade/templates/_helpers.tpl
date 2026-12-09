{{/*
每款的資源名稱：<release>-<遊戲>。呼叫時傳 (dict "root" $ "id" <遊戲>)。
*/}}
{{- define "arcade.name" -}}
{{- printf "%s-%s" .root.Release.Name .id | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "arcade.selectorLabels" -}}
app.kubernetes.io/name: {{ .id }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
{{- end -}}

{{- define "arcade.labels" -}}
{{ include "arcade.selectorLabels" . }}
app.kubernetes.io/component: server
app.kubernetes.io/part-of: realtime-arcade
app.kubernetes.io/version: {{ .root.Values.image.tag | quote }}
app.kubernetes.io/managed-by: {{ .root.Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .root.Chart.Name .root.Chart.Version }}
{{- end -}}

{{/*
映像參照：倉庫:標籤，有摘要時加 @摘要（和部署包的寫法相同）。標籤必填、不收 latest：叢集與主機要能對得上是哪一版。
*/}}
{{- define "arcade.image" -}}
{{- $i := .Values.image -}}
{{- if not $i.repository -}}
{{- fail "image.repository 必填：映像倉庫，例如 ECR 倉庫的網址" -}}
{{- end -}}
{{- if not $i.tag -}}
{{- fail "image.tag 必填：不可覆寫的標籤（sha-<7> 或 vX.Y.Z）" -}}
{{- end -}}
{{- if eq $i.tag "latest" -}}
{{- fail "image.tag 不收 latest：要用不可覆寫的標籤，叢集與主機才對得上是哪一版" -}}
{{- end -}}
{{- printf "%s:%s" $i.repository $i.tag -}}
{{- with $i.digest -}}@{{ . }}{{- end -}}
{{- end -}}

{{/*
某一款的設定：defaults 的每個欄位，overrides.<遊戲> 有寫就整個取代（空字串也算有寫，所以搶記憶體能把 goMemLimit 清掉）。
回傳 JSON，呼叫端用 fromJson 取回。
*/}}
{{- define "arcade.settings" -}}
{{- $d := .root.Values.defaults -}}
{{- $o := index .root.Values.overrides .id | default dict -}}
{{- $s := dict -}}
{{- range $k, $v := $d -}}
{{- $_ := set $s $k (hasKey $o $k | ternary (index $o $k) $v) -}}
{{- end -}}
{{- toJson $s -}}
{{- end -}}
