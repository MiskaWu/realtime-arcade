#!/usr/bin/env bash
# ci-changes.sh：Makefile 與 games/<id>/game.mk 的變更要讓全部的層都跑（lessons L-031）；其他路徑照舊只觸發對應的層。
# 封閉：暫存 git repo 放一份腳本，基準分支用 refs/remotes/origin/<base> 假造。
source "$(dirname "$0")/lib/script-test.sh" || exit 1

mkrepo() { # $1 名稱 $2 要改的檔案；基準 commit 之後只改這一個檔
  local d
  d=$(newrepo "$1") || exit 1
  mkdir -p "$d/scripts" "$d/games/g/internal/sim" "$d/games/g/docs"
  cp "$here/ci-changes.sh" "$d/scripts/"
  : >"$d/Makefile"; : >"$d/games/g/game.mk"; : >"$d/games/g/docs/note.md"
  commit_all "$d" base && git -C "$d" update-ref refs/remotes/origin/base HEAD
  printf 'x\n' >>"$d/$2"; commit_all "$d" change
  echo "$d"
}
out_of() { (cd "$1" && scripts/ci-changes.sh pull_request base); }
all_true() { local o; o=$(out_of "$1") || return 1; [[ $(grep -c '=true' <<<"$o") == 5 ]]; }
none_true() { local o; o=$(out_of "$1") || return 1; ! grep -q '=true' <<<"$o"; }

d=$(mkrepo m1 Makefile);              expect 0 "改 Makefile：五個輸出全部 true" all_true "$d"
d=$(mkrepo m2 games/g/game.mk);       expect 0 "改 games/<id>/game.mk：五個輸出全部 true" all_true "$d"
d=$(mkrepo m3 games/g/docs/note.md);  expect 0 "只改文件：沒有任何輸出是 true" none_true "$d"

# 共用的前端測試工具（tools/netsim、tools/uicheck）是 L4 的一部分：改了要跑前端那幾層
web_true() { local o; o=$(out_of "$1") || return 1; grep -qx 'web=true' <<<"$o"; }
d=$(newrepo t1) || exit 1
mkdir -p "$d/scripts" "$d/tools/netsim/src"; cp "$here/ci-changes.sh" "$d/scripts/"; : >"$d/tools/netsim/src/a.ts"
commit_all "$d" base && git -C "$d" update-ref refs/remotes/origin/base HEAD
printf 'x\n' >>"$d/tools/netsim/src/a.ts"; commit_all "$d" change
expect 0 "改 tools/netsim：web=true" web_true "$d"

# 平台模組的頁面檔（嵌進服務的 .js、.css、.html、圖）：Go 測試讀它們、L4 的頁面測試測它們，改了要跑 go 與 web 那幾層
go_web_true() { local o; o=$(out_of "$1") || return 1; grep -qx 'go=true' <<<"$o" && grep -qx 'web=true' <<<"$o"; }
for f in static/console.js static/style.css templates/page.html static/office-header.webp; do
  d=$(newrepo "p-${f//\//-}") || exit 1
  mkdir -p "$d/scripts" "$d/platform/gm/cmd/server/static" "$d/platform/gm/cmd/server/templates"; cp "$here/ci-changes.sh" "$d/scripts/"
  : >"$d/platform/gm/cmd/server/$f"; : >"$d/platform/gm/README.md"
  commit_all "$d" base && git -C "$d" update-ref refs/remotes/origin/base HEAD
  printf 'x\n' >>"$d/platform/gm/cmd/server/$f"; commit_all "$d" change
  expect 0 "改 platform/gm 的 $f：go=true、web=true" go_web_true "$d"
done
# 平台模組的文件不觸發任何層
printf 'x\n' >>"$d/platform/gm/README.md"; commit_all "$d" docs; git -C "$d" update-ref refs/remotes/origin/base HEAD~1
expect 0 "只改 platform/gm 的 README：沒有任何輸出是 true" none_true "$d"

finish ci-changes.test
