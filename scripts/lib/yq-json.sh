# 把 workflow 的 YAML 解析成 JSON，給 check-review-check.sh 與 check-workflow-shell.sh 共用（lessons L-022、L-024）。
# 用法：source 之後呼叫 yq_json <YAML 檔>。成功回 0，單一份文件的 JSON 放在變數 json；
# 失敗回 1，原因放在變數 json_err（解析失敗、輸出不是 JSON、一個檔有多份文件，都算失敗：判斷不了的檔不能放行）。
#
# 只拿 yq 的 stdout 當 JSON；stderr 另外收，成功時轉印到 stderr，不混進要解析的輸出。
# 乾淨機器第一次跑 `go tool` 會在 stderr 印「go: downloading …」，混進來就解不出 JSON，只在 CI 的冷快取上壞（L-024）。
#
# 解析器一律是這個檔所在 repo 的 tools/yq（釘版）：審查 workflow 掃的是 PR 的檔，PR 改不到基準分支的解析器。
# YQ 可換成別的可執行檔（只給測試塞替身用），參數與 yq 相同。
yq_mod="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../tools/yq" && pwd)" || return 1
yq_run() {
  if [[ -n ${YQ:-} ]]; then "$YQ" "$@"; else go -C "$yq_mod" tool yq "$@"; fi
}
yq_json() {
  local errf rc docs
  json='' json_err=''
  errf=$(mktemp) || { json_err="建不了暫存檔"; return 1; }
  # 檔案從標準輸入餵進去：go -C 換了目錄，相對路徑會失效。錨點照規格合併（不加旗標時 yq 會先警告再照舊行為合併）。
  json=$(yq_run --yaml-fix-merge-anchor-to-spec -o=json -I=0 'explode(.)' - <"$1" 2>"$errf")
  rc=$?
  json_err=$(<"$errf")
  rm -f "$errf"
  if ((rc != 0)); then json_err="yq 結束碼 $rc：$json_err"; return 1; fi
  [[ -n $json_err ]] && printf '%s\n' "$json_err" >&2
  if ! docs=$(jq -s length <<<"$json" 2>&1); then json_err="yq 的輸出不是 JSON：$docs"; return 1; fi
  if [[ $docs != 1 ]]; then json_err="一個檔有 $docs 份 YAML 文件，只能有一份"; return 1; fi
}
