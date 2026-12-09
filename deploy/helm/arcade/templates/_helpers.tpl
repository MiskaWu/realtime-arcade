{{/*
每款的資源名稱：<release>-<遊戲>。呼叫時傳 (dict "root" $ "id" <遊戲>)。
*/}}
{{- define "arcade.name" -}}
{{- printf "%s-%s" .root.Release.Name .id | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
遊戲名稱：和結構描述的 gameId 同一條規則。名稱會進資源名稱、標籤與指令，部署端用 --skip-schema-validation 關掉結構描述時
也要擋：帶換行的名稱會變成 YAML 結構（#111 資安審查）。每個 range $id 的開頭呼叫，不輸出任何東西。
*/}}
{{- define "arcade.checkGameId" -}}
{{- if not (regexMatch "^[a-z][a-z0-9-]{0,40}[a-z0-9]$" (toString .)) -}}
{{- fail (printf "games 的名稱 %q 不合格：小寫英數與連字號，2～42 字，英文字母開頭" (toString .)) -}}
{{- end -}}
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
映像參照：倉庫:標籤@摘要（和部署包的寫法相同）。摘要必填：標籤可以被改指別的映像，摘要才釘得住拉到的是哪一份。
標籤也必填、不收 latest：給人看是哪一版，版本標籤也用它。結構描述擋過一次，這裡再擋：部署端可以關掉結構描述。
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
{{- if not (regexMatch "^sha256:[0-9a-f]{64}$" (toString ($i.digest | default ""))) -}}
{{- fail "image.digest 必填：sha256:<64 位十六進位>，映像寫成 倉庫:標籤@摘要，叢集與主機拉到的才是同一份" -}}
{{- end -}}
{{- printf "%s:%s@%s" $i.repository $i.tag $i.digest -}}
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
