#!/usr/bin/env bash
# pr-check.sh 的回歸測試（lessons L-028）：CI 只在 PR 跑、只需要 git 的檢查，本機 make verify-l0 與 verify-fast 照跑。
# 釘住：本機的基準是 HEAD 與 origin/main 的分岔點；在 main 上、沒有 origin/main、分支上還沒有自己的 commit
# （只有帶 --needs-commits 的提交訊息檢查）時略過，印一行原因、結束碼 0，不安靜略過；PR_BASE 有值（CI）時照用、不略過；CI=true 而 PR_BASE 是空的就失敗，不略過。
# 外層的 CI 與 PR_BASE 不能滲進來（GitHub Actions 會設 CI=true）：本機的情況一律清掉，CI 的情況自己帶。
# 封閉：暫存 repo 放一份腳本，不碰工作中的 repo。
source "$(dirname "$0")/lib/script-test.sh" || exit 1

mkrepo() { # $1 名稱：main 上有遊戲 a 的 sim 檔與測試檔，origin/main 指向它；切到還沒有 commit 的分支 work
  local d
  d=$(newrepo "$1") || exit 1
  mkdir -p "$d/scripts" "$d/games/a/internal/sim" || exit 1
  cp "$here/pr-check.sh" "$here/check-sim-tests.sh" "$here/check-commit-msgs.sh" "$here/check-commit-msg.sh" "$d/scripts/" || exit 1
  printf 'package sim\n\nfunc F() int { return 1 }\n' >"$d/games/a/internal/sim/x.go"
  printf 'package sim\n\nimport "testing"\n\nfunc TestF(t *testing.T) {}\n' >"$d/games/a/internal/sim/x_test.go"
  commit_all "$d" "chore: 基準" && git -C "$d" update-ref refs/remotes/origin/main HEAD || exit 1
  git -C "$d" checkout -q -b work || exit 1
  echo "$d"
}
edit() { printf '// change\n' >>"$1/games/a/internal/sim/$2"; }
note() { echo "$2" >>"$1/note.md"; }
run() { (cd "$1" && shift && env -u CI -u PR_BASE scripts/pr-check.sh "$@"); }
sims=scripts/check-sim-tests.sh
msgs=(--needs-commits scripts/check-commit-msgs.sh)

# 動到 sim 要附測試（憲法第 5 條）
d=$(mkrepo s1); edit "$d" x.go; commit_all "$d" "feat(a): 改 sim"
expect_out 1 "分支動了 sim 沒附測試：擋下並點名那款遊戲" "a：動到 sim 原始碼但沒有動到任何測試" run "$d" "$sims"
d=$(mkrepo s2); edit "$d" x.go; edit "$d" x_test.go; commit_all "$d" "feat(a): 改 sim 並附測試"
expect_out 0 "分支動了 sim 也附了測試：通過" "a：sim 變更附有測試" run "$d" "$sims"
d=$(mkrepo s3); edit "$d" x.go
expect_out 1 "分支還沒有 commit、工作樹動了 sim 沒附測試：照樣擋下（沒有 --needs-commits 就不略過）" "a：動到 sim 原始碼" run "$d" "$sims"
d=$(mkrepo s4); note "$d" 分支; commit_all "$d" "docs: 分支"
git -C "$d" checkout -q main && edit "$d" x.go && commit_all "$d" "feat(a): 主線改 sim" && git -C "$d" update-ref refs/remotes/origin/main HEAD && git -C "$d" checkout -q work
expect_out 0 "主線在分岔點之後動了 sim：不算這個分支的變更" "未動到 sim 原始碼" run "$d" "$sims"
d=$(mkrepo s5); edit "$d" x.go; commit_all "$d" "feat(a): 改 sim"; git -C "$d" checkout -q --detach work
expect_out 1 "分離 HEAD（不在 main 上）：照樣檢查" "a：動到 sim 原始碼" run "$d" "$sims"

# 略過：印一行原因、結束碼 0
d=$(mkrepo k1); git -C "$d" checkout -q main; edit "$d" x.go
expect_out 0 "在 main 上：略過並印原因" "略過 check-sim-tests：目前在 main 上" run "$d" "$sims"
d=$(mkrepo k2); edit "$d" x.go; commit_all "$d" "feat(a): 改 sim"; git -C "$d" update-ref -d refs/remotes/origin/main
expect_out 0 "沒有 origin/main：略過並印原因" "略過 check-sim-tests：沒有 origin/main" run "$d" "$sims"
d=$(mkrepo k3)
expect_out 0 "分支上還沒有自己的 commit：提交訊息檢查略過並印原因" "略過 check-commit-msgs：分支上還沒有自己的 commit" run "$d" "${msgs[@]}"

# 提交訊息與作者信箱（憲法第 11、15 條）
d=$(mkrepo m1); note "$d" x; commit_all "$d" "改了一點東西"
expect_out 1 "分支上有不合格的提交訊息：擋下" "不符 Conventional Commits" run "$d" "${msgs[@]}"
d=$(mkrepo m2); note "$d" x; git -C "$d" add -A && git -C "$d" -c user.name=t -c user.email=someone@example.com -c commit.gpgsign=false commit -q -m "docs: 用了個人信箱"
expect_out 1 "分支上有非 noreply 信箱的 commit：擋下" "不是 GitHub noreply" run "$d" "${msgs[@]}"
d=$(mkrepo m3); note "$d" x; commit_all "$d" "docs: 補說明"; note "$d" y; commit_all "$d" "docs: 再補"
expect_out 0 "分支上的提交訊息都合格：通過並只數分支自己的 commit" "2 個 commit 通過" run "$d" "${msgs[@]}"

# PR_BASE 有值（CI 傳 origin/<基準分支>）：照用，不略過
ci() { (cd "$1" && shift && env CI=true PR_BASE="$1" scripts/pr-check.sh "${@:2}"); }
d=$(mkrepo c1); git -C "$d" checkout -q main
expect_out 1 "PR_BASE 有值時不因在 main 上略過：範圍裡沒有 commit 照樣擋下（CI 的基準保護）" "找不到要檢查的 commit" ci "$d" origin/main "${msgs[@]}"
d=$(mkrepo c2); edit "$d" x.go; commit_all "$d" "feat(a): 改 sim"; git -C "$d" update-ref -d refs/remotes/origin/main
expect_out 1 "PR_BASE 指定的基準照用：沒有 origin/main 也不略過" "a：動到 sim 原始碼" ci "$d" main "$sims"
d=$(mkrepo c3)
expect_out 1 "PR_BASE 讀不到：擋下，不略過" "" ci "$d" origin/nope "$sims"

# CI=true 而 PR_BASE 是空的（ci.yml 的步驟漏了 env）：失敗並說明，在 main 上或沒有 origin/main 也不略過
ci_nobase() { (cd "$1" && shift && env -u PR_BASE CI=true scripts/pr-check.sh "$@"); }
d=$(mkrepo n1); edit "$d" x.go; edit "$d" x_test.go; commit_all "$d" "feat(a): 改 sim 並附測試"
expect_out 1 "CI=true 沒有 PR_BASE：一般分支也失敗並說明" "CI 裡沒有 PR_BASE" ci_nobase "$d" "$sims"
d=$(mkrepo n2); git -C "$d" checkout -q main
expect_out 1 "CI=true 沒有 PR_BASE：在 main 上也不略過" "CI 裡沒有 PR_BASE" ci_nobase "$d" "$sims"
d=$(mkrepo n3); git -C "$d" update-ref -d refs/remotes/origin/main
expect_out 1 "CI=true 沒有 PR_BASE：沒有 origin/main 也不略過" "CI 裡沒有 PR_BASE" ci_nobase "$d" "${msgs[@]}"

finish pr-check.test
