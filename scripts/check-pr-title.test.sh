#!/usr/bin/env bash
# check-pr-title.sh 的回歸測試：標題就是 squash 後 main 上的提交訊息第一行，規則和 check-commit-msg.sh 是同一份。
source "$(dirname "$0")/lib/script-test.sh" || exit 1
t() { PR_TITLE=$1 PR_BODY=${2-} "$here/check-pr-title.sh"; }
crlf=$'## 做了什麼\r\n\r\n修了一個錯。\r\n\r\nLesson: L-033\r\n'

expect 0 "feat 加範圍" t "feat(ci): 加上 PR 標題檢查"
expect 0 "沒有範圍的 docs" t "docs: 改正 ci.yml 開頭的說明"
expect 0 "revert" t "revert: 退回上一顆"
expect 0 "fix 的說明有 Lesson 行" t "fix(scripts): 清掉 MAKEFLAGS" $'修了。\n\nLesson: L-033'
expect 0 "fix 的說明是 CRLF、Lesson 行照樣認得" t "fix(scripts): 清掉 MAKEFLAGS" "$crlf"
expect 0 "fix 寫 Lesson: none（理由）" t "fix(docs): 錯字" $'Lesson: none（拼字錯誤）'
expect_out 1 "fix 沒有 Lesson 行" "Lesson" t "fix(scripts): 清掉 MAKEFLAGS" "修了。"
expect_out 1 "Lesson 不在行首不算" "Lesson" t "fix(scripts): 清掉 MAKEFLAGS" "見 Lesson: L-033"
expect_out 1 "不是 Conventional Commits" "Conventional Commits" t "Fix the CI"
expect_out 1 "範圍有大寫" "Conventional Commits" t "feat(CI): 加檢查"
expect_out 1 "冒號後面沒有訊息" "Conventional Commits" t "feat: "
expect_out 1 "標題是空的" "PR_TITLE 是空的" t ""
finish check-pr-title
