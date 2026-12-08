#!/usr/bin/env bash
# golden-init.sh 的測試：憲法第 5 條，已有黃金重播就拒絕覆寫（要走 golden-update，會先詢問擁有者）。
# 「已有」不能只看工作樹：已進 git 但被刪掉、或基準 origin/main 上有，也算已有（lessons L-029）。
# 封閉：暫存 git repo 放一份腳本與假的 go（只記下被呼叫，不真的錄製），不碰工作中的 repo。
source "$(dirname "$0")/lib/script-test.sh" || exit 1

mkfix() { # $1 名稱：一款有 cmd/replay 的遊戲 g，PATH 前面放假 go
  local d
  d=$(newrepo "$1") || exit 1
  mkdir -p "$d/scripts" "$d/games/g/cmd/replay" "$d/games/g/testdata/golden" "$d/bin"
  cp "$here/golden-init.sh" "$d/scripts/golden-init.sh"
  : >"$d/games/g/cmd/replay/main.go"
  printf '#!/usr/bin/env bash\necho "go $*" >>"$FAKE_LOG"\n' >"$d/bin/go"
  chmod +x "$d/bin/go"
  echo "$d"
}
run() { # $1 目錄：在暫存 repo 跑 golden-init g，記下假 go 有沒有被呼叫
  : >"$1/log"
  (cd "$1" && PATH="$1/bin:$PATH" FAKE_LOG="$1/log" scripts/golden-init.sh g)
}
recorded() { [[ -s $1/log ]]; }

d=$(mkfix gi1); echo x >"$d/games/g/testdata/golden/a.replay.pb"
commit_all "$d"
expect_out 1 "golden-init：工作樹有黃金檔，拒絕" "golden-update" run "$d"
recorded "$d" && { echo "失敗  拒絕時不該呼叫 go"; fail=1; }

d=$(mkfix gi2); echo x >"$d/games/g/testdata/golden/a.replay.pb"
commit_all "$d"; rm "$d/games/g/testdata/golden/a.replay.pb"
expect_out 1 "golden-init：黃金檔已進 git、工作樹被刪掉，拒絕" "golden-update" run "$d"
recorded "$d" && { echo "失敗  已追蹤被刪時不該重錄"; fail=1; }

d=$(mkfix gi3); echo x >"$d/games/g/testdata/golden/a.replay.pb"
commit_all "$d"; git -C "$d" update-ref refs/remotes/origin/main HEAD
git -C "$d" rm -q games/g/testdata/golden/a.replay.pb && commit_all "$d" "刪掉黃金檔"
expect_out 1 "golden-init：基準 origin/main 上有黃金檔、這條分支已刪掉並提交，拒絕" "golden-update" run "$d"
recorded "$d" && { echo "失敗  基準上有時不該重錄"; fail=1; }

d=$(mkfix gi4); : >"$d/games/g/testdata/golden/.keep"
commit_all "$d"; git -C "$d" update-ref refs/remotes/origin/main HEAD
expect 0 "golden-init：第一次（工作樹、git、基準都沒有黃金檔）放行並呼叫錄製" run "$d"
recorded "$d" || { echo "失敗  放行時該呼叫 go record"; fail=1; }

finish golden-init.test
