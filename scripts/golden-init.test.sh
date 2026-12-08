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
commit_all "$d"; before=$(cksum <"$d/games/g/testdata/golden/a.replay.pb")
expect_out 1 "golden-init：工作樹有黃金檔，拒絕" "golden-update" run "$d"
[[ $(cksum <"$d/games/g/testdata/golden/a.replay.pb") == "$before" ]] || { echo "失敗  拒絕時黃金檔的內容被動了"; fail=1; }
recorded "$d" && { echo "失敗  拒絕時不該呼叫 go"; fail=1; }

d=$(mkfix gi2); echo x >"$d/games/g/testdata/golden/a.replay.pb"
commit_all "$d"; rm "$d/games/g/testdata/golden/a.replay.pb"
expect_out 1 "golden-init：黃金檔已進 git、工作樹被刪掉，拒絕" "golden-update" run "$d"
recorded "$d" && { echo "失敗  已追蹤被刪時不該重錄"; fail=1; }
compgen -G "$d/games/g/testdata/golden/*.replay.pb" >/dev/null && { echo "失敗  已追蹤被刪時，拒絕後不該長出黃金檔"; fail=1; }

d=$(mkfix gi3); echo x >"$d/games/g/testdata/golden/a.replay.pb"
commit_all "$d"; git -C "$d" update-ref refs/remotes/origin/main HEAD
git -C "$d" rm -q games/g/testdata/golden/a.replay.pb && commit_all "$d" "刪掉黃金檔"
expect_out 1 "golden-init：基準 origin/main 上有黃金檔、這條分支已刪掉並提交，拒絕" "golden-update" run "$d"
recorded "$d" && { echo "失敗  基準上有時不該重錄"; fail=1; }

d=$(mkfix gi4); : >"$d/games/g/testdata/golden/.keep"
commit_all "$d"; git -C "$d" update-ref refs/remotes/origin/main HEAD
expect 0 "golden-init：第一次（工作樹、git、基準都沒有黃金檔）放行並呼叫錄製" run "$d"
recorded "$d" || { echo "失敗  放行時該呼叫 go record"; fail=1; }

# 突變：把拒絕那段（if [[ -n $have ]]…fi）整段拿掉，已有黃金檔也會放行並呼叫錄製，證明上面的斷言咬得到。
d=$(mkfix gi5); echo x >"$d/games/g/testdata/golden/a.replay.pb"; commit_all "$d"
awk '/^if \[\[ -n \$have \]\]; then/ { skip = 1 } !skip { print } skip && /^fi$/ { skip = 0 }' "$here/golden-init.sh" >"$d/scripts/golden-init.sh"
grep -q '已有黃金重播（' "$d/scripts/golden-init.sh" && { echo "失敗  突變前提：拒絕那段沒有被拿掉"; fail=1; }
expect 0 "突變：拿掉拒絕那段，已有黃金檔也放行（所以上面的拒絕案例會轉紅）" run "$d"
recorded "$d" || { echo "失敗  突變版本放行時該呼叫 go record"; fail=1; }

# 基準讀不到時寧可拒絕：origin/main 存在（rev-parse 過）但讀不了樹（這裡讓它指到 blob，ls-tree 失敗），不能當成「基準上沒有」而放行。
d=$(mkfix gi6); : >"$d/games/g/testdata/golden/.keep"; commit_all "$d"
git -C "$d" update-ref refs/remotes/origin/main "$(git -C "$d" hash-object -w "$d/games/g/cmd/replay/main.go")"
git -C "$d" rev-parse --verify -q refs/remotes/origin/main >/dev/null || { echo "失敗  gi6 前提：origin/main 要存在"; fail=1; }
git -C "$d" ls-tree -r --name-only refs/remotes/origin/main >/dev/null 2>&1 && { echo "失敗  gi6 前提：ls-tree 該失敗（指到的不是 tree）"; fail=1; }
expect_out 1 "golden-init：基準 origin/main 存在但讀不到樹，拒絕並說讀不到" "讀不到" run "$d"
recorded "$d" && { echo "失敗  讀不到基準時不該呼叫 go"; fail=1; }
d=$(mkfix gi6m); : >"$d/games/g/testdata/golden/.keep"; commit_all "$d"
git -C "$d" update-ref refs/remotes/origin/main "$(git -C "$d" hash-object -w "$d/games/g/cmd/replay/main.go")"
sed 's#|| { echo "讀不到 .*; exit 1; }##' "$here/golden-init.sh" >"$d/scripts/golden-init.sh"
grep -q '讀不到' "$d/scripts/golden-init.sh" && { echo "失敗  突變前提：|| 拒絕分支沒有被拿掉"; fail=1; }
expect 0 "突變：拿掉讀不到就拒絕的 || 分支，讀不到基準也放行（所以 gi6 會轉紅）" run "$d"
recorded "$d" || { echo "失敗  突變版本放行時該呼叫 go record"; fail=1; }

# 基準存在、但基準上沒有這款的黃金目錄：放行（只有「讀不到」才拒絕，不能把「沒有」也擋掉）。
d=$(mkfix gi7); : >"$d/games/g/testdata/golden/.keep"; commit_all "$d"
git -C "$d" update-ref refs/remotes/origin/main HEAD
git -C "$d" rm -q -r games/g/testdata && commit_all "$d" "基準之後才有的目錄不在基準上" && git -C "$d" update-ref refs/remotes/origin/main HEAD
mkdir -p "$d/games/g/testdata/golden"
expect 0 "golden-init：origin/main 存在、基準上沒有這個目錄，放行並呼叫錄製" run "$d"
recorded "$d" || { echo "失敗  基準上沒有該目錄時該呼叫 go record"; fail=1; }

finish golden-init.test
