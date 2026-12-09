#!/usr/bin/env bash
# 演練的準備段：讀劇本、建置各遊戲的伺服器與驅動、展開計畫檔，並讓驅動先檢查一次參數（任何一款不行就不往下）。
# 本機由 run.sh 呼叫（建本機架構）；雲端由 gameday.yml 呼叫（linux/arm64：臨時機器是 arm64，沒有 Go）。
# 用法：prepare.sh <包目錄>；環境：SCENARIO（預設 tools/gameday/scenarios/default.yaml）、GAMEDAY_GOOS／GAMEDAY_GOARCH（執行檔的目標，預設本機；
#       不用 GOOS／GOARCH：會連讀劇本的 go tool yq 一起換成目標架構，在 CI 上跑不起來）
# 產出：execute.sh、cloud/（機器端腳本）、bin/<遊戲>-{server,bot}、plans/<遊戲>.json、migrations-<遊戲>/（有遷移的遊戲）、bin/goose（有遷移時）、
#       games.txt（一行一款，順序決定埠號）、scenario.yaml、scenario.env（劇本名稱、路徑、sha256、commit、Go 版本）
set -uo pipefail
cd "$(dirname "$0")/../.." || exit 1
source scripts/lib/yq-json.sh || exit 1
out=${1:?包目錄}
SCENARIO=${SCENARIO:-tools/gameday/scenarios/default.yaml}
[[ -f $SCENARIO ]] || { echo "找不到劇本 $SCENARIO"; exit 1; }
yq_json "$SCENARIO" || { echo "劇本 $SCENARIO 解析失敗：$json_err"; exit 1; }
scenario=$json
sha=$(shasum -a 256 "$SCENARIO") || exit 1
sha=${sha%% *}
games=()
while read -r g; do games+=("$g"); done < <(jq -r '.games | keys_unsorted[]' <<<"$scenario")
((${#games[@]})) || { echo "劇本沒有列任何遊戲"; exit 1; }
for g in "${games[@]}"; do
  [[ -d games/$g/internal/gameday ]] || { echo "$g 還沒有演練驅動（games/$g/internal/gameday）"; exit 1; }
done
[[ ! -e $out || -z $(ls -A "$out") ]] || { echo "包目錄 $out 不是空的：換一個，或先刪掉它"; exit 1; }
mkdir -p "$out/bin" "$out/plans" "$out/check" || exit 1
cp "$SCENARIO" "$out/scenario.yaml" || exit 1
# 包要能自己在機器上跑：執行段與雲端機器端的腳本一起放進去
cp tools/gameday/execute.sh "$out/" && cp -R tools/gameday/cloud "$out/cloud" || exit 1
printf '%s\n' "${games[@]}" >"$out/games.txt" || exit 1
commit=$(scripts/commit-id.sh) || exit 1
gover=$(go env GOVERSION) || exit 1
printf 'SCENARIO_NAME=%q\nSCENARIO_PATH=%q\nSCENARIO_SHA256=%s\nCOMMIT=%s\nGO=%s\n' \
  "$(jq -r .name <<<"$scenario")" "$SCENARIO" "$sha" "$commit" "$gover" >"$out/scenario.env" || exit 1

host_os=$(go env GOHOSTOS) host_arch=$(go env GOHOSTARCH) || exit 1
tos=${GAMEDAY_GOOS:-$host_os} tarch=${GAMEDAY_GOARCH:-$host_arch}
cross=0
[[ $tos != "$host_os" || $tarch != "$host_arch" ]] && cross=1
# 包要上傳：拿掉除錯資訊（堆疊追蹤照樣有）。交叉編譯時關掉 cgo，執行檔不依賴機器上的 libc。
target() { GOOS=$tos GOARCH=$tarch CGO_ENABLED=$((cross ? 0 : $(go env CGO_ENABLED))) go build -trimpath -ldflags='-s -w' "$@"; }
for i in "${!games[@]}"; do
  g=${games[$i]}
  target -o "$out/bin/$g-server" "./games/$g/cmd/server" || { echo "$g 伺服器建置失敗"; exit 1; }
  target -o "$out/bin/$g-bot" "./games/$g/cmd/bot" || { echo "$g bot 建置失敗"; exit 1; }
  checker=$out/bin/$g-bot
  if ((cross)); then # 目標架構的執行檔在這裡跑不了：另建一份本機的來檢查計畫檔
    checker=$out/check/$g-bot
    go build -o "$checker" "./games/$g/cmd/bot" || { echo "$g bot（檢查用）建置失敗"; exit 1; }
  fi
  if [[ -d games/$g/db/migrations ]]; then cp -R "games/$g/db/migrations" "$out/migrations-$g" || exit 1; fi
  jq --arg game "$g" --arg sha "$sha" --argjson gi "$i" -f tools/gameday/plan.jq <<<"$scenario" >"$out/plans/$g.json" ||
    { echo "$g 的計畫檔展開失敗"; exit 1; }
  "$checker" gameday --check --plan "$out/plans/$g.json" 2>"$out/check/$g.log" ||
    { echo "$g 的計畫檔沒過驅動的檢查："; cat "$out/check/$g.log"; exit 1; }
done
# 雲端的機器上沒有 Go：有遷移的遊戲連 goose 一起建（本機的遷移由 make 先做，用不到這一份）
if ((cross)) && compgen -G "$out/migrations-*" >/dev/null; then
  target -modfile=tools/go.mod -o "$out/bin/goose" github.com/pressly/goose/v3/cmd/goose || { echo "goose 建置失敗"; exit 1; }
fi
rm -r "$out/check" || exit 1
echo "演練包：${#games[@]} 款（${games[*]}），劇本 $(jq -r .name <<<"$scenario")，commit $commit，$gover $tos/$tarch"
