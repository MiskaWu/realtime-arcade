#!/usr/bin/env bash
# check-readme-front.sh 的回歸測試（驗收 I1–I4）。
# 由 make test-scripts 在誘餌 repo 裡執行；每條檢查一組「一定過」與一組「一定不過」（lessons L-014），資料在暫存目錄現做。
# 用法：check-readme-front.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

# 做一個合格的 repo：README 首屏有數字表、連結都存在、有已知限制，沒有禁用詞
good() { # $1 名稱；印出路徑
  local d
  d=$(newrepo "$1") || exit 1
  mkdir -p "$d/docs/results" "$d/scripts"
  echo '{"games":[{"hours":13.2}]}' >"$d/docs/results/r.json"
  : >"$d/scripts/readme-banned-terms.txt"
  printf '# T\n\n簡介，連到 [規格](docs/spec.md) 與 [外部](https://example.com/x) 與 [本頁](#已知限制)。\n\n<!-- numbers:begin -->\n| 項目 | 結果 | 出處 |\n|---|---|---|\n| 規格到可玩（小時） | 13.2 | [r.json](docs/results/r.json) |\n| 效能 | 進行中 | — |\n<!-- numbers:end -->\n\n## 已知限制\n\n- 第一條\n- 第二條\n\n---\n\n## 目錄\n\n這裡之後不是首屏，TBD 在這裡沒關係。\n' >"$d/README.md"
  echo x >"$d/docs/spec.md"
  echo "$d"
}
chk() { env CHECK_ROOT="$1" "$here/check-readme-front.sh"; }

d=$(good r1)
expect 0 "合格的首屏通過" chk "$d"

d=$(good r2); sed -i.bak 's/^簡介，/簡介，【待量：x】，/' "$d/README.md"
expect_out 1 "I1：首屏有待量標記就擋" "I1" chk "$d"
d=$(good r3); sed -i.bak 's/^簡介，/簡介 TBD，/' "$d/README.md"
expect_out 1 "I1：首屏有 TBD 就擋" "I1" chk "$d"
d=$(good r4); sed -i.bak 's/| 13.2 |/| 99.9 |/' "$d/README.md"
expect_out 1 "I1：數字不在結果檔裡就擋" "99.9" chk "$d"
d=$(good r5); sed -i.bak 's#| \[r.json\](docs/results/r.json) |#| 口頭說的 |#' "$d/README.md"
expect_out 1 "I1：有數字的列沒有連到結果檔就擋" "I1" chk "$d"
d=$(good r6); sed -i.bak 's#docs/results/r.json)#docs/results/none.json)#' "$d/README.md"
expect_out 1 "I1：連到不存在的結果檔就擋" "none.json" chk "$d"

d=$(good r7); rm "$d/docs/spec.md"
expect_out 1 "I2：首屏連結指向不存在的檔案就擋" "docs/spec.md" chk "$d"
d=$(good r8); sed -i.bak 's#(docs/spec.md)#(docs/spec.md\#章節)#' "$d/README.md"
expect 0 "I2：連結帶錨點時只看檔案存在" chk "$d"

d=$(good r9); printf '資深工程師專家\n' >"$d/scripts/readme-banned-terms.txt"; sed -i.bak 's/^簡介，/簡介，資深工程師專家，/' "$d/README.md"
expect_out 1 "I3：首屏有禁用詞（自我評級、公司名稱、求職用語）就擋" "I3" chk "$d"
d=$(good r10); printf '資深工程師專家\n' >"$d/scripts/readme-banned-terms.txt"
printf '\n文末提到 資深工程師專家 不在首屏\n' >>"$d/README.md"
expect 0 "I3：禁用詞在首屏之外不管" chk "$d"
d=$(good r11); rm "$d/scripts/readme-banned-terms.txt"
expect_out 1 "I3：沒有禁用詞清單就擋（檢查不能靜默變空）" "readme-banned-terms" chk "$d"

d=$(good r12); sed -i.bak 's/^## 已知限制/## 其他/' "$d/README.md"
expect_out 1 "I4：首屏沒有已知限制一節就擋" "I4" chk "$d"
d=$(good r13); sed -i.bak '/^- 第一條/d; /^- 第二條/d' "$d/README.md"
expect_out 1 "I4：已知限制一節是空的就擋" "I4" chk "$d"

d=$(good r14); sed -i.bak 's/^## 目錄/## 別的/' "$d/README.md"
expect_out 1 "找不到首屏的結尾（## 目錄）就擋" "目錄" chk "$d"

finish check-readme-front
