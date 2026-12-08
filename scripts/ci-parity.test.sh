#!/usr/bin/env bash
# 本機的 verify-l0 要涵蓋 CI l0-static 跑的每個 make 目標（lessons L-028），而且每款遊戲自己的 buf.gen.yaml 要帶同一段受管模式。
# 只讀 .github/workflows/ci.yml 與 Makefile、games/*/buf.gen.yaml，不改任何東西；突變案例在暫存目錄的副本上做。
# 為什麼需要：本機 L0 少了 gen-check 與 staticcheck，CI 才抓得到的錯誤被回報成「L0 全綠」。
source "$(dirname "$0")/lib/script-test.sh" || exit 1
root=$(cd "$here/.." && pwd)

# CI l0-static 工作的內容（到下一個工作之前）。
l0_block() { awk '/^  l0-static:/ { on = 1; next } on && /^  [a-z0-9-]+:/ { exit } on' "$1"; }
# 不經 make 的 run（PR 專用的腳本）：已知例外清單；新增的不在清單裡就算讀不懂，要有人決定它算不算要和 verify-l0 對齊。
non_make_ok='scripts/check-sim-tests.sh scripts/check-pr-evidence.sh scripts/check-commit-msgs.sh'
# 每個 `run:` 行（有沒有 `- name:` 在前面都認）的內容；一行一筆。
ci_runs() { l0_block "$1" | sed -nE 's/^ *(- )?run: *//p'; }
# CI l0-static 裡每個 `run: make …` 的目標（去掉變數指定與只做準備的 setup-ci）。
# 讀不懂的寫法（`run: |` 多行、不在例外清單的非 make 指令、含 make 的行沒被解析到）回 2 並印出那一行，不安靜略過。
ci_targets() { # $1 = ci.yml
  local runs line first n_make n_parsed=0
  runs=$(ci_runs "$1")
  while IFS= read -r line; do
    [[ -z $line ]] && continue
    first=${line%% *}
    if [[ $first == make ]]; then
      n_parsed=$((n_parsed + 1))
      echo "${line#make }" | tr ' ' '\n' | grep -vE '^$|=|^setup-ci$'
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
for t in test-scripts check-docs check-no-payment check-governance check-public check-secrets-history; do
  grep -qx "$t" <(ci_targets "$root/.github/workflows/ci.yml") || { echo "失敗  ci_targets 沒讀到有名字的步驟裡的 $t"; fail=1; }
  sed "/^verify-l0:/ s/ $t / /" "$root/Makefile" >"$work/m/Makefile.no-$t"
  expect_out 1 "突變：verify-l0 拿掉 $t 要擋下" "$t" covered "$root/.github/workflows/ci.yml" "$work/m/Makefile.no-$t"
done
# 讀不懂的寫法要回 2 並點名，不能安靜略過：多行 run、不在例外清單的非 make 指令、有名字步驟裡藏在 env 之後的 make 以外寫法。
awk '{ print } /^      - run: make lint-web web-build-check/ { print "      - run: |\n          make brand-new-check" }' "$root/.github/workflows/ci.yml" >"$work/m/ci-multi.yml"
expect_out 1 "突變：run: | 多行區塊要擋下並點名" "讀不懂的 run" covered "$work/m/ci-multi.yml" "$root/Makefile"
awk '{ print } /^      - run: make lint-web web-build-check/ { print "      - run: scripts/brand-new.sh" }' "$root/.github/workflows/ci.yml" >"$work/m/ci-script.yml"
expect_out 1 "突變：新增不在例外清單的非 make run 要擋下並點名" "scripts/brand-new.sh" covered "$work/m/ci-script.yml" "$root/Makefile"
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
