#!/usr/bin/env bash
# spec-hours.sh 的回歸測試（驗收 B17：規格到可玩的時數）。
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；資料與 git 歷史在暫存目錄現做，
# 每個行為一組「一定過」與一組「一定不過」（lessons L-014）。用法：spec-hours.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

# 在 $1 repo 做一顆指定時間（UTC 的 ISO 字串）的 commit，印出 hash
commit_at() { # $1 目錄 $2 時間 $3 訊息 $4 要寫的檔案（相對路徑）
  local d=$1 t=$2 msg=$3 f=$4
  mkdir -p "$d/$(dirname "$f")"
  echo "$msg" >>"$d/$f"
  git -C "$d" add -A
  GIT_AUTHOR_DATE=$t GIT_COMMITTER_DATE=$t tgit -C "$d" commit -q -m "$msg" || exit 1
  git -C "$d" rev-parse --short=12 HEAD
}

# 標準樣本：規格 2026-12-01T00:00Z、可玩版 2026-12-01T10:00:00Z，相隔剛好 10 小時
sample() { # $1 名稱；印出 repo 路徑，並把可玩 commit 寫在 $work/$1.playable
  local d
  d=$(newrepo "$1") || exit 1
  commit_at "$d" 2026-12-01T00:00:00Z "docs(demo): 規格 (#4)" games/demo/RULES.md >/dev/null
  commit_at "$d" 2026-12-01T05:00:00Z "docs(demo): 規格補充" games/demo/docs/spec/a.md >/dev/null
  commit_at "$d" 2026-12-01T10:00:00Z "feat(demo): 第一個可玩版 (#9)" games/demo/web/app.ts >"$work/$1.playable"
  echo "$d"
}
tsv() { # $1 repo $2 playable（可空） → 寫 scripts/spec-hours.tsv 並 commit 不到歷史裡（放在 repo 外）
  printf 'game\tspec_paths\tplayable_commit\tplayable_note\ndemo\tgames/demo/RULES.md,games/demo/docs/spec\t%s\t備註\n' "${2:--}" >"$work/$(basename "$1").tsv"
  echo "$work/$(basename "$1").tsv"
}
run() { # $1 repo $2 tsv；其餘參數轉給腳本
  local d=$1 t=$2
  shift 2
  env CHECK_ROOT="$d" SPEC_HOURS_TSV="$t" "$here/spec-hours.sh" "$@"
}
hours_of() { jq -r '.games[0].hours' "$1/docs/results/spec-hours.json"; }

d=$(sample s1); t=$(tsv "$d" "$(cat "$work/s1.playable")")
expect 0 "離線：用 commit 時間算出結果檔" run "$d" "$t" --offline
expect 0 "離線：規格起點取最早的規格 commit，時數 10" test "$(hours_of "$d")" = 10
expect 0 "結果檔記下起點的來源是 commit" test "$(jq -r '.games[0].start_source' "$d/docs/results/spec-hours.json")" = commit
expect 0 "--check：結果檔和重算一致" run "$d" "$t" --offline --check
echo '{}' >"$d/docs/results/spec-hours.json"
expect 1 "--check：結果檔過期就擋" run "$d" "$t" --offline --check

d=$(sample s2); t=$(tsv "$d" "")
expect 0 "可玩版還沒合併：標待定、時數是 null" run "$d" "$t" --offline
expect 0 "待定的那列 status 是 pending" test "$(jq -r '.games[0].status' "$d/docs/results/spec-hours.json")" = pending
expect 0 "待定的那列沒有時數" test "$(hours_of "$d")" = null

d=$(sample s3); t=$(tsv "$d" "deadbeef")
expect_out 1 "可玩版 commit 不在歷史裡就擋" "deadbeef" run "$d" "$t" --offline

d=$(sample s4); t=$(tsv "$d" "$(cat "$work/s4.playable")")
sed -i.bak 's#games/demo/RULES.md,games/demo/docs/spec#games/nothing/here#' "$t"
expect_out 1 "規格路徑沒有任何歷史就擋" "沒有歷史" run "$d" "$t" --offline

# 可玩版早於規格（填錯 commit）要擋
d=$(newrepo s5) || exit 1
commit_at "$d" 2026-12-01T00:00:00Z "feat(demo): 可玩 (#9)" games/demo/web/app.ts >"$work/s5.playable"
commit_at "$d" 2026-12-01T05:00:00Z "docs(demo): 規格" games/demo/RULES.md >/dev/null
t=$(tsv "$d" "$(cat "$work/s5.playable")")
expect_out 1 "可玩版早於規格就擋" "早於" run "$d" "$t" --offline

# 有 gh：規格 PR 開啟時間比 commit 早 3 小時，要用 PR 開啟時間
d=$(sample s6); t=$(tsv "$d" "$(cat "$work/s6.playable")")
mkdir -p "$work/bin-ok" "$work/bin-bad"
cat >"$work/bin-ok/gh" <<'EOF'
#!/usr/bin/env bash
# 假 gh：只認 pr view 4，回傳 2026-11-30T21:00:00Z（比 commit 早 3 小時）
[[ "$*" == *"pr view 4"* ]] && { echo 2026-11-30T21:00:00Z; exit 0; }
exit 1
EOF
printf '#!/usr/bin/env bash\nexit 1\n' >"$work/bin-bad/gh"
chmod +x "$work/bin-ok/gh" "$work/bin-bad/gh"
expect 0 "有 gh：用規格 PR 的開啟時間" env PATH="$work/bin-ok:$PATH" CHECK_ROOT="$d" SPEC_HOURS_TSV="$t" "$here/spec-hours.sh"
expect 0 "PR 開啟時間起算，時數 13" test "$(hours_of "$d")" = 13
expect 0 "來源記成 pr_opened" test "$(jq -r '.games[0].start_source' "$d/docs/results/spec-hours.json")" = pr_opened
expect 0 "gh 查不到：退回 commit 時間，仍然通過" env PATH="$work/bin-bad:$PATH" CHECK_ROOT="$d" SPEC_HOURS_TSV="$t" "$here/spec-hours.sh"
expect 0 "退回後時數 10、來源 commit" test "$(hours_of "$d")" = 10

finish spec-hours
