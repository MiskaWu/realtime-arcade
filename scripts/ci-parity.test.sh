#!/usr/bin/env bash
# 本機的 verify-l0 要涵蓋 CI gate（憲法閘門）與 l0-static 跑的每個 make 目標（lessons L-028），而且每款遊戲自己的 buf.gen.yaml 要帶同一段受管模式。
# 只讀 .github/workflows/ci.yml 與 Makefile、games/*/buf.gen.yaml，不改任何東西；突變案例在暫存目錄的副本上做。
# 為什麼需要：本機 L0 少了 gen-check 與 staticcheck，CI 才抓得到的錯誤被回報成「L0 全綠」。
source "$(dirname "$0")/lib/script-test.sh" || exit 1
root=$(cd "$here/.." && pwd)

# CI gate 與 l0-static 兩個工作的內容（各自到下一個工作之前）。
l0_block() { awk '/^  (gate|l0-static):/ { on = 1; next } /^  [a-z0-9-]+:/ { on = 0 } on' "$1"; }
# 不經 make 的 run：已知例外清單，只剩 l0-static 讀閘門結果的串接（ci-need.sh 讀的是 CI 的 needs，本機沒有）。
# 要讀 PR 說明與標題的檢查在 pr-text.yml，不在這兩個工作裡（#114 P-21 之後）。只需要 git 的 PR 專用檢查一律經 make，
# 本機 verify-l0 才跑得到同一個目標（lessons L-028 第三個症狀：#138 本機 L0 綠、CI 紅在動到 sim 要附測試）。
# 新增的不在清單裡就算讀不懂，要有人決定它算不算要和 verify-l0 對齊。
non_make_ok='scripts/ci-need.sh'
# 每個 `run:` 行（有沒有 `- name:` 在前面都認）的內容；一行一筆。
ci_runs() { l0_block "$1" | sed -nE 's/^ *(- )?run: *//p'; }
# CI gate 與 l0-static 裡每個 `run: make …` 的目標（去掉變數指定與只做準備的 setup-ci、setup-gate）。
# 讀不懂的寫法（`run: |` 多行、不在例外清單的非 make 指令、含 make 的行沒被解析到）回 2 並印出那一行，不安靜略過。
ci_targets() { # $1 = ci.yml
  local runs line first n_make n_parsed=0
  runs=$(ci_runs "$1")
  while IFS= read -r line; do
    [[ -z $line ]] && continue
    first=${line%% *}
    if [[ $first == make ]]; then
      n_parsed=$((n_parsed + 1))
      echo "${line#make }" | tr ' ' '\n' | grep -vE '^$|=|^setup-(ci|gate)$'
    elif [[ " $non_make_ok " == *" $first "* ]]; then
      :
    else
      echo "ci.yml 的 l0-static 有讀不懂的 run：$line（多行區塊、或不經 make 又不在 ci-parity.test.sh 的例外清單）" >&2
      return 2
    fi
  done <<<"$runs"
  n_make=$(l0_block "$1" | grep -vE '^ *#' | grep -c 'make ')
  if ((n_make != n_parsed)); then
    echo "ci.yml 的 l0-static 有 $n_make 行含 make，只解析到 $n_parsed 行：$(l0_block "$1" | grep -vE '^ *#' | grep 'make ' | grep -vE '^ *(- )?run: *make ' | head -n 3)" >&2
    return 2
  fi
}
# verify-l0 的前置目標。
l0_targets() { # $1 = Makefile
  sed -n 's/^verify-l0: *//p' "$1" | sed 's/ *##.*//' | tr ' ' '\n' | grep -v '^$' | sort -u
}
covered() { # $1 = ci.yml、$2 = Makefile：CI 有、verify-l0 沒有的目標，有就失敗並列出
  local ci l0 missing
  ci=$(ci_targets "$1" | sort -u) && l0=$(l0_targets "$2") || return 2
  [[ -n $ci && -n $l0 ]] || { echo "讀不到目標清單（ci.yml 的 l0-static 或 Makefile 的 verify-l0 格式變了）"; return 2; }
  missing=$(comm -23 <(echo "$ci") <(echo "$l0"))
  [[ -z $missing ]] || { echo "CI l0-static 有、verify-l0 沒有：$(echo $missing)"; return 1; }
}
# 一款遊戲的 managed 區塊（從 `managed:` 到下一個頂層鍵之前）要和根目錄的一樣。
managed_block() { awk '/^managed:/ { on = 1; print; next } on && /^[^ #]/ { exit } on' "$1"; }
buf_managed() { # $1 = 根目錄的 buf.gen.yaml、其餘 = 各遊戲的
  local want got f
  want=$(managed_block "$1")
  [[ -n $want ]] || { echo "根目錄的 buf.gen.yaml 沒有 managed 區塊"; return 2; }
  shift
  for f in "$@"; do
    got=$(managed_block "$f")
    [[ $got == "$want" ]] || { echo "$f 的 managed 區塊和根目錄的 buf.gen.yaml 不同（少了受管模式，描述子裡的選項會不見）"; return 1; }
  done
}

expect_out 0 "現況：verify-l0 涵蓋 CI l0-static 的全部 make 目標" "" covered "$root/.github/workflows/ci.yml" "$root/Makefile"
for t in staticcheck gen-check; do
  grep -qx "$t" <(ci_targets "$root/.github/workflows/ci.yml") || { echo "失敗  前提：CI l0-static 應該有 $t"; fail=1; }
  grep -qx "$t" <(l0_targets "$root/Makefile") || { echo "失敗  verify-l0 缺 $t"; fail=1; }
done

# 突變：從 verify-l0 拿掉一個目標，要擋下並點名。
mkdir "$work/m" && cp "$root/Makefile" "$work/m/Makefile" || exit 1
sed '/^verify-l0:/ s/ gen-check//' "$work/m/Makefile" >"$work/m/Makefile.nogen" && cmp -s "$work/m/Makefile" "$work/m/Makefile.nogen" && { echo "失敗  突變前提：verify-l0 該有 gen-check"; fail=1; }
expect_out 1 "突變：verify-l0 少 gen-check 要擋下" "gen-check" covered "$root/.github/workflows/ci.yml" "$work/m/Makefile.nogen"
# 突變：CI 新增一個 make 目標、verify-l0 沒跟上；兩種寫法都要抓到（有 `- name:` 的步驟，run 行前面沒有 `- `）。
awk '{ print } /- run: make lint-web web-build-check/ { print "      - run: make brand-new-check" }' "$root/.github/workflows/ci.yml" >"$work/m/ci.yml"
grep -q brand-new-check "$work/m/ci.yml" || { echo "失敗  突變前提：ci.yml 找不到插入點"; fail=1; }
expect_out 1 "突變：CI 新增（- run: 寫法）而 verify-l0 沒有要擋下" "brand-new-check" covered "$work/m/ci.yml" "$root/Makefile"
awk '{ print } /^      - run: make lint-web web-build-check/ { print "      - name: 新步驟\n        run: make brand-new-check" }' "$root/.github/workflows/ci.yml" >"$work/m/ci-named.yml"
grep -q '^        run: make brand-new-check' "$work/m/ci-named.yml" || { echo "失敗  突變前提：有名字的步驟沒插進去"; fail=1; }
expect_out 1 "突變：CI 新增有名字的步驟（run 前沒有 - ）而 verify-l0 沒有要擋下" "brand-new-check" covered "$work/m/ci-named.yml" "$root/Makefile"
# 現況裡有名字的步驟（test-scripts 等）真的有被讀到。
for t in test-scripts check-docs check-no-payment check-governance check-public check-secrets-history check-sim-tests check-commit-msgs; do
  grep -qx "$t" <(ci_targets "$root/.github/workflows/ci.yml") || { echo "失敗  ci_targets 沒讀到有名字的步驟裡的 $t"; fail=1; }
  sed "/^verify-l0:/ s/ $t / /" "$root/Makefile" >"$work/m/Makefile.no-$t"
  expect_out 1 "突變：verify-l0 拿掉 $t 要擋下" "$t" covered "$root/.github/workflows/ci.yml" "$work/m/Makefile.no-$t"
done
# 讀不懂的寫法要回 2 並點名，不能安靜略過：多行 run、不在例外清單的非 make 指令、有名字步驟裡藏在 env 之後的 make 以外寫法。
awk '{ print } /^      - run: make lint-web web-build-check/ { print "      - run: |\n          make brand-new-check" }' "$root/.github/workflows/ci.yml" >"$work/m/ci-multi.yml"
expect_out 1 "突變：run: | 多行區塊要擋下並點名" "讀不懂的 run" covered "$work/m/ci-multi.yml" "$root/Makefile"
awk '{ print } /^      - run: make lint-web web-build-check/ { print "      - run: scripts/brand-new.sh" }' "$root/.github/workflows/ci.yml" >"$work/m/ci-script.yml"
expect_out 1 "突變：新增不在例外清單的非 make run 要擋下並點名" "scripts/brand-new.sh" covered "$work/m/ci-script.yml" "$root/Makefile"
# CI 只在 PR 跑、只需要 git 的檢查（lessons L-028 第三個症狀）：CI 經 make 呼叫（上面的迴圈已要求 verify-l0 有），
# 收工前的 verify-fast 也跑同一個目標，兩個目標都經 pr-check.sh 解析基準（本機略過的條件與 CI 的 PR_BASE 都在那裡）。
pr_targets='check-sim-tests check-commit-msgs'
fast_targets() { sed -nE 's/.*"\$\{MAKE:-make\}" -s ([a-z0-9-]+).*/\1/p' "$1"; } # $1 = verify-fast.sh：經 make 跑的目標
fast_has() { grep -qx "$2" <(fast_targets "$1"); }
recipe() { awk -v t="$2" '$0 ~ "^" t ":" { on = 1; next } on && /^\t/ { print; next } on { exit }' "$1"; } # $1 = Makefile、$2 = 目標
via_pr_check() { # $1 = Makefile
  recipe "$1" check-sim-tests | grep -qx $'\tscripts/pr-check.sh scripts/check-sim-tests.sh' || { echo "check-sim-tests 沒有經 pr-check.sh 跑 check-sim-tests.sh：$(recipe "$1" check-sim-tests)"; return 1; }
  recipe "$1" check-commit-msgs | grep -qx $'\tscripts/pr-check.sh --needs-commits scripts/check-commit-msgs.sh' || { echo "check-commit-msgs 沒有經 pr-check.sh --needs-commits 跑 check-commit-msgs.sh：$(recipe "$1" check-commit-msgs)"; return 1; }
}
for t in $pr_targets; do
  expect 0 "verify-fast 也跑 $t" fast_has "$root/scripts/verify-fast.sh" "$t"
  grep -vE -- "-s $t([^a-z0-9-]|\$)" "$root/scripts/verify-fast.sh" >"$work/m/verify-fast.no-$t"
  expect 1 "突變：verify-fast 拿掉 $t 要擋下" fast_has "$work/m/verify-fast.no-$t" "$t"
done
expect 0 "現況：兩個目標都經 pr-check.sh 跑對的腳本" via_pr_check "$root/Makefile"
sed $'s|^\tscripts/pr-check.sh scripts/check-sim-tests.sh$|\tscripts/check-sim-tests.sh origin/main|' "$root/Makefile" >"$work/m/Makefile.direct"
cmp -s "$root/Makefile" "$work/m/Makefile.direct" && { echo "失敗  突變前提：Makefile 找不到 check-sim-tests 的配方行"; fail=1; }
expect_out 1 "突變：check-sim-tests 不經 pr-check.sh、直接比 origin/main 要擋下" "check-sim-tests 沒有經 pr-check.sh" via_pr_check "$work/m/Makefile.direct"
# 突變：CI 改回直接呼叫腳本（#138 時的形狀，本機 L0 跑不到），要當成讀不懂的 run 擋下並點名。
sed 's|run: make check-sim-tests$|run: scripts/check-sim-tests.sh "origin/$BASE_REF"|' "$root/.github/workflows/ci.yml" >"$work/m/ci-direct.yml"
grep -q 'run: scripts/check-sim-tests.sh' "$work/m/ci-direct.yml" || { echo "失敗  突變前提：ci.yml 找不到 run: make check-sim-tests"; fail=1; }
expect_out 1 "突變：CI 改回直接呼叫 check-sim-tests.sh 要擋下並點名" "scripts/check-sim-tests.sh" covered "$work/m/ci-direct.yml" "$root/Makefile"
# 跑這兩個目標的 CI 步驟都要傳 PR_BASE，而且只在 pull_request 跑：漏了 PR_BASE，CI 裡的 pr-check.sh 會失敗（CI=true），
# 這裡在靜態檢查就先擋下（#143 資安快審的建議）。
step_of() { # $1 = ci.yml、$2 = 目標：l0-static 裡 run 是 `make <目標>` 的那一步（從 `- ` 開頭到下一步之前）
  l0_block "$1" | awk -v t="$2" '
    /^      - / { if (hit) { printf "%s", buf; done = 1; exit } buf = "" }
    { buf = buf $0 "\n" }
    $0 ~ ("run: make " t "$") { hit = 1 }
    END { if (hit && !done) printf "%s", buf }'
}
pr_base_passed() { # $1 = ci.yml
  local t s
  for t in $pr_targets; do
    s=$(step_of "$1" "$t")
    [[ -n $s ]] || { echo "ci.yml 的 l0-static 找不到 run: make $t 的步驟"; return 1; }
    grep -qF 'PR_BASE: origin/${{ github.base_ref }}' <<<"$s" || { echo "ci.yml 跑 $t 的步驟沒有傳 PR_BASE: origin/\${{ github.base_ref }}"; return 1; }
    grep -qF "github.event_name == 'pull_request'" <<<"$s" || { echo "ci.yml 跑 $t 的步驟不是只在 pull_request 跑"; return 1; }
  done
}
expect 0 "現況：跑兩個目標的 CI 步驟都傳 PR_BASE、只在 pull_request 跑" pr_base_passed "$root/.github/workflows/ci.yml"
drop_pr_base() { # $1 = 目標：拿掉緊接在 `run: make <目標>` 前面的那一行 PR_BASE
  awk -v t="$1" '
    held != "" { if ($0 ~ ("run: make " t "$")) { held = ""; print; next } print held; held = "" }
    /^ *PR_BASE: / { held = $0; next }
    { print }
    END { if (held != "") print held }' "$root/.github/workflows/ci.yml"
}
for t in $pr_targets; do
  drop_pr_base "$t" >"$work/m/ci-nobase-$t.yml"
  cmp -s "$root/.github/workflows/ci.yml" "$work/m/ci-nobase-$t.yml" && { echo "失敗  突變前提：ci.yml 找不到 $t 那一步的 PR_BASE"; fail=1; }
  expect_out 1 "突變：拿掉 $t 那一步的 PR_BASE 要擋下並點名" "跑 $t 的步驟沒有傳 PR_BASE" pr_base_passed "$work/m/ci-nobase-$t.yml"
done
awk '/- name: 憲法第 11、15 條/ { on = 1 } on && /if:/ { sub(/ && github.event_name == .pull_request./, ""); on = 0 } { print }' "$root/.github/workflows/ci.yml" >"$work/m/ci-always.yml"
cmp -s "$root/.github/workflows/ci.yml" "$work/m/ci-always.yml" && { echo "失敗  突變前提：提交訊息那一步的 if 沒有改到"; fail=1; }
expect_out 1 "突變：提交訊息那一步不限 pull_request 要擋下" "跑 check-commit-msgs 的步驟不是只在 pull_request 跑" pr_base_passed "$work/m/ci-always.yml"

# 推上 main 的 squash commit 也查提交訊息（訊息是合併時寫的，PR 裡查過的不算數）：基準是推送前的那顆。
push_checked() { # $1 = ci.yml
  local s
  s=$(l0_block "$1" | awk '
    /^      - / { if (hit) exit; buf = ""; push = 0 }
    { buf = buf $0 "\n" }
    /github.event_name == .push./ { push = 1 }
    push && /run: make check-commit-msgs$/ { hit = 1 }
    END { if (hit) printf "%s", buf }')
  [[ -n $s ]] || { echo "ci.yml 沒有在 push 時跑 make check-commit-msgs 的步驟"; return 1; }
  grep -qF 'PR_BASE: ${{ github.event.before }}' <<<"$s" || { echo "ci.yml 在 push 時跑 check-commit-msgs 的步驟沒有傳 PR_BASE: \${{ github.event.before }}"; return 1; }
}
expect 0 "現況：推上 main 時也查提交訊息，基準是推送前的那顆" push_checked "$root/.github/workflows/ci.yml"
sed "s/github.event_name == 'push'/github.event_name == 'never'/" "$root/.github/workflows/ci.yml" >"$work/m/ci-nopush.yml"
cmp -s "$root/.github/workflows/ci.yml" "$work/m/ci-nopush.yml" && { echo "失敗  突變前提：ci.yml 找不到 push 時的步驟"; fail=1; }
expect_out 1 "突變：推上 main 時不查提交訊息要擋下" "沒有在 push 時跑" push_checked "$work/m/ci-nopush.yml"

# 憲法閘門在任何 PR 的程式之前跑（#114 P-21）：gate 不依賴別的工作、只裝 Go 與閘門的工具模組、不還原快取；
# 其他每個工作都經 needs 等到它；l0-static（必要檢查）不論閘門過不過都跑，最後一步讀閘門的結果
# （閘門沒過時後面的工作被略過，略過的必要檢查 GitHub 當成通過）。解析後的 YAML 判斷，不靠縮排。
source "$here/lib/yq-json.sh" || exit 1
gate_first() { # $1 = ci.yml
  local why
  yq_json "$1" || { echo "ci.yml 解析不了：$json_err"; return 2; }
  why=$(jq -r '
    . as $w
    | def reach($j): $j == "gate" or ([$w.jobs[$j].needs // empty] | flatten | any(.[]; . as $x | reach($x)));
    ($w.jobs.gate // null) as $g
    | if $g == null then "沒有 gate 工作"
      elif ($g.needs // null) != null then "gate 不能依賴別的工作，要最先跑"
      else
        ([$g.steps[] | select(.uses != null) | .uses | sub("@.*"; "")] - ["actions/checkout", "actions/setup-go"]) as $extra
        | ([$g.steps[] | select(.run != null) | .run | select(test("^make (setup-gate|check-[a-z0-9 -]+)$") | not)]) as $odd
        | if ($extra | length) > 0 then "gate 只能用 checkout 與 setup-go，多了：\($extra | join("、"))"
          elif ([$g.steps[] | select((.uses // "") | startswith("actions/setup-go")) | .with.cache] != [false]) then "gate 的 setup-go 要關掉快取（cache: false）"
          elif ($odd | length) > 0 then "gate 只能跑 make setup-gate 與 make check-*，多了：\($odd | join("、"))"
          else
            ([$w.jobs | keys[] | select(. != "gate") | select(reach(.) | not)]) as $loose
            | ($w.jobs["l0-static"]) as $l0
            | if ($loose | length) > 0 then "這些工作沒有經 needs 等到 gate：\($loose | join("、"))"
              elif (($l0.if // "") | test("!cancelled\\(\\)") | not) then "l0-static 的 if 要有 !cancelled()：閘門沒過也要跑，結果才看得全"
              elif ([$l0.steps[-1] | .run, .env.GATE_RESULT] != ["scripts/ci-need.sh gate \"$GATE_RESULT\"", "${{ needs.gate.result }}"]) then "l0-static 最後一步要用 ci-need.sh 讀 needs.gate.result"
              else empty end
          end
      end' <<<"$json") || { echo "gate_first：jq 失敗"; return 2; }
  [[ -z $why ]] || { echo "$why"; return 1; }
}
expect 0 "現況：憲法閘門最先跑、其他工作等它、l0-static 帶它的結果" gate_first "$root/.github/workflows/ci.yml"
gate_mut() { # $1 = 名稱、$2 = 輸出要含的字、$3 = 套在 ci.yml 上的 yq 運算式
  yq_run "$3" - <"$root/.github/workflows/ci.yml" >"$work/m/ci-gate.yml" 2>"$work/m/ci-gate.err" ||
    { echo "失敗  突變前提：$1 的運算式套不上"; fail=1; return; }
  expect_out 1 "突變：$1 要擋下" "$2" gate_first "$work/m/ci-gate.yml"
}
gate_mut "gate 先裝 node 套件" "gate 只能跑" '.jobs.gate.steps += [{"run": "make setup-ci"}]'
gate_mut "gate 多用一個 action" "gate 只能用 checkout 與 setup-go" '.jobs.gate.steps += [{"uses": "pnpm/action-setup@0000000000000000000000000000000000000000"}]'
gate_mut "gate 的 setup-go 開快取" "要關掉快取" '(.jobs.gate.steps[] | select(.uses == "actions/setup-go*") | .with.cache) = true'
gate_mut "gate 等別的工作" "gate 不能依賴別的工作" '.jobs.gate.needs = "changes"'
gate_mut "changes 不等 gate" "沒有經 needs 等到 gate" 'del(.jobs.changes.needs)'
gate_mut "l0-static 不等 gate" "沒有經 needs 等到 gate" 'del(.jobs["l0-static"].needs)'
gate_mut "l0-static 在閘門沒過時被略過" "!cancelled()" '.jobs["l0-static"].if = "vars.CI_ENABLED == '"'"'true'"'"'"'
gate_mut "l0-static 不讀閘門的結果" "ci-need.sh" 'del(.jobs["l0-static"].steps[-1])'

# 突變：同一行 make 的第二個以後的目標也要檢查（拿掉 vuln）。
sed '/^verify-l0:/ s/ vuln / /' "$root/Makefile" >"$work/m/Makefile.novuln"
expect_out 1 "突變：同一行 make 的第二個以後的目標也要檢查" "vuln" covered "$root/.github/workflows/ci.yml" "$work/m/Makefile.novuln"

# buf 產生設定：現況，以及拿掉受管模式的突變。
games=("$root"/games/*/buf.gen.yaml)
[[ -e ${games[0]} ]] || games=()
expect_out 0 "現況：各遊戲的 buf.gen.yaml 帶同一段受管模式" "" buf_managed "$root/buf.gen.yaml" "${games[@]}"
if ((${#games[@]})); then
  awk '/^managed:/ { skip = 1; next } skip && /^[^ #]/ { skip = 0 } !skip' "${games[0]}" >"$work/m/buf.gen.yaml"
  expect_out 1 "突變：遊戲的 buf.gen.yaml 少了受管模式要擋下" "managed" buf_managed "$root/buf.gen.yaml" "$work/m/buf.gen.yaml"
  sed 's|gen/go$|gen/other|' "${games[0]}" >"$work/m/buf.gen.yaml"
  expect_out 1 "突變：受管模式的 go_package_prefix 不同要擋下" "managed" buf_managed "$root/buf.gen.yaml" "$work/m/buf.gen.yaml"
fi

finish ci-parity.test
