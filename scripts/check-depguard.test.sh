#!/usr/bin/env bash
# check-depguard.sh 的樣式段（#186）：子目錄樣式 "<前綴>/**/<檔名樣式>" 一定要配頂層樣式 "<前綴>/<檔名樣式>"。
# 探針段要跑 golangci-lint，不在這裡測（make lint-depguard 在 L0 對真的設定跑；改之前對 main 跑的結果寫在 #186 的 PR）。
# 封閉：假的 .golangci.yml 放在暫存目錄，CHECK_ROOT 指過去，不碰工作中的 repo。
source "$(dirname "$0")/lib/script-test.sh" || exit 1

# mkcfg <名稱> <規則的 files 清單（每行一個樣式）>：建一個只有一條 depguard 規則的設定
mkcfg() {
  local d=$work/$1 line
  mkdir -p "$d" || exit 1
  {
    printf 'linters:\n  settings:\n    depguard:\n      rules:\n        # 註解行要略過\n        demo-rule:\n          files:\n'
    while IFS= read -r line; do [[ -n $line ]] && printf '            - "%s"\n' "$line"; done <<<"$2"
    printf '          deny:\n            - pkg: example.com/x\n              desc: "x"\n    forbidigo:\n      forbid: []\n'
  } >"$d/.golangci.yml"
  echo "$d"
}
check() { CHECK_ROOT=$1 bash "$here/check-depguard.sh"; }

d=$(mkcfg ok '**/games/a/internal/room/*.go
**/games/a/internal/room/**/*.go')
expect_out 0 "頂層與子目錄樣式都有：通過" "子目錄樣式都配了頂層樣式" check "$d"
d=$(mkcfg gap '**/games/a/internal/room/**/*.go')
expect_out 1 "只有子目錄樣式：擋下並點名規則與缺的樣式" "demo-rule：有「**/games/a/internal/room/**/*.go」卻沒有「**/games/a/internal/room/*.go」" check "$d"
d=$(mkcfg gaptest '**/games/a/internal/sim/**/*_test.go')
expect_out 1 "測試檔樣式也要配頂層" "**/games/a/internal/sim/*_test.go" check "$d"
d=$(mkcfg neg '$all
!**/games/a/**/*.go')
expect_out 1 "排除樣式只排子目錄：擋下（頂層的檔沒被排除）" "!**/games/a/*.go" check "$d"
d=$(mkcfg other '$all
!**/games/a/**')
expect 0 "結尾是 /** 的樣式本來就涵蓋頂層：通過" check "$d"
mkdir -p "$work/norules" && printf 'linters:\n  settings:\n    depguard:\n      rules: {}\n' >"$work/norules/.golangci.yml"
expect_out 1 "讀不到任何規則（格式變了）：失敗，不默默通過" "讀不到任何 depguard 規則" check "$work/norules"
# 別條規則有頂層樣式，不能替這條補上
mkdir -p "$work/cross" && cat >"$work/cross/.golangci.yml" <<'YML'
linters:
  settings:
    depguard:
      rules:
        one:
          files:
            - "**/games/a/internal/room/**/*.go"
          deny:
            - pkg: example.com/x
        two:
          files:
            - "**/games/a/internal/room/*.go"
          deny:
            - pkg: example.com/y
YML
expect_out 1 "頂層樣式寫在別條規則：仍擋下這條" "one：有" check "$work/cross"

finish check-depguard.test
