#!/usr/bin/env bash
# tools/gameday/plan.jq 的回歸測試：劇本展開成各遊戲的計畫檔。
# 族群照佔比分配 bot 數（最大餘數法、整數運算）、同一份劇本展開結果固定、劇本層的錯誤要擋下並說出原因；
# 另外確認 repo 裡的預設劇本展開得出來。由 make test-scripts 在誘餌 repo 裡執行。用法：gameday-plan.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1
plan_jq=$here/../tools/gameday/plan.jq

scenario() { # $1 = 對基本劇本的 jq 修改（預設不改）
  jq -n --argjson base '{
    "version": 1, "name": "t", "seed": 7, "duration": "30s",
    "populations": {"casual": {"share": 30}, "normal": {"share": 35}, "whale": {"share": 10},
      "flaky": {"share": 15, "network": {"send_delay_ms": [80, 400], "reconnect_every": "20s"}},
      "malicious": {"share": 10, "malicious": {"every": "4s"}}},
    "games": {"demo": {"bots": 16, "play": {"casual": {"x": 1}, "normal": {"x": 2}, "whale": {"x": 3}, "flaky": {"x": 4}, "malicious": {"x": 5, "attacks": ["a"]}}}}
  }' "\$base | ${1:-.}"
}
expand() { jq --arg game "${2:-demo}" --arg sha s --argjson gi 1 -f "$plan_jq" "$1"; }

scenario >"$work/ok.json"
# 16 × (30, 35, 10, 15, 10)% = 4.8, 5.6, 1.6, 2.4, 1.6：整數部分 13，餘下 3 個給餘數最大的 casual（80），
# 再來 normal 與 whale 同為 60，照劇本裡的順序 normal 先。浮點運算時 5.6 的小數比 1.6 的小，順序會反過來。
counts() { expand "$work/ok.json" | jq -ce '[.bots | group_by(.population)[] | {(.[0].population): length}] | add'; }
expect_out 0 "分配：最大餘數法、同分照順序" '{"casual":5,"flaky":2,"malicious":1,"normal":6,"whale":2}' counts
shape() {
  expand "$work/ok.json" | jq -e '
    (.bots | length) == 16 and .plan == 1 and .game == "demo" and .scenario == "t" and .duration == "30s"
    and ([.bots[].name] | unique | length) == 16 and all(.bots[]; (.name | length) <= 16)
    and ([.bots[].seed] | unique | length) == 16 and .bots[0].seed == 7101
    and all(.bots[] | select(.population == "flaky"); .network.reconnect_every == "20s")
    and all(.bots[] | select(.population == "malicious"); .malicious.every == "4s" and .play.attacks == ["a"])
    and all(.bots[] | select(.population != "malicious"); has("malicious") | not)'
}
expect 0 "計畫檔：名稱與種子不重複、族群行為帶到每個 bot" shape
same() { local a b; a=$(expand "$work/ok.json") && b=$(expand "$work/ok.json") && [[ -n $a && $a == "$b" ]]; }
expect 0 "同一份劇本展開結果固定" same

scenario '.games.demo.duration = "1m"' >"$work/dur.json"
expect_out 0 "遊戲自己的 duration 優先" '"1m"' sh -c 'jq --arg game demo --arg sha s --argjson gi 0 -f "$1" "$2" | jq .duration' _ "$plan_jq" "$work/dur.json"

scenario '.populations.casual.share = 31' >"$work/sum.json"
expect_out 1 "佔比加總不是 100" "加總要是 100" expand "$work/sum.json"
scenario '.populations.casual.share = 29.5 | .populations.normal.share = 35.5' >"$work/frac.json"
expect_out 1 "佔比不是整數" "share 要是整數" expand "$work/frac.json"
scenario 'del(.games.demo.play.whale)' >"$work/miss.json"
expect_out 1 "遊戲缺一個族群的玩法" "缺族群 whale" expand "$work/miss.json"
expect_out 1 "劇本裡沒有這款遊戲" "沒有遊戲 nope" expand "$work/ok.json" nope
scenario '.version = 2' >"$work/ver.json"
expect_out 1 "不認得的劇本版本" "version 要是 1" expand "$work/ver.json"
scenario '.games.demo.bots = 0' >"$work/zero.json"
expect_out 1 "沒有 bot" "bots 要是正整數" expand "$work/zero.json"

default_expands() { # repo 裡的預設劇本：每款遊戲都展開得出來，bot 數與劇本一致
  source "$here/lib/yq-json.sh" || return 1
  yq_json "$here/../tools/gameday/scenarios/default.yaml" || { echo "$json_err"; return 1; }
  local g want got
  while read -r g; do
    want=$(jq --arg g "$g" '.games[$g].bots' <<<"$json")
    got=$(jq --arg game "$g" --arg sha s --argjson gi 0 -f "$plan_jq" <<<"$json" | jq '.bots | length') || return 1
    [[ $got == "$want" ]] || { echo "$g：展開 $got 個 bot，劇本寫 $want"; return 1; }
  done < <(jq -r '.games | keys_unsorted[]' <<<"$json")
}
expect 0 "預設劇本展開得出來" default_expands

finish gameday-plan
