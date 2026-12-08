#!/usr/bin/env bash
# check-versions.sh：部署映像（Dockerfile 的 GO_IMAGE、NODE_IMAGE）與映像 workflow（image.yml 的 GO_VERSION、NODE_VERSION）
# 也要等於 docs/references.md 登記的 Go、Node.js 版本；基底映像與部署 workflow 直接拉的映像要釘摘要、摘要要登記（憲法第 9 條）。
# 封閉：讀真的 repo，只把被測的兩個檔換成暫存目錄裡的副本（MR_DOCKERFILE、MR_IMAGE_WORKFLOW），不寫任何東西回 repo。
source "$(dirname "$0")/lib/script-test.sh" || exit 1
root=$(cd "$here/.." && pwd) || exit 1

variant() { # $1 來源檔（相對 repo 根目錄） $2 副本名稱 $3 sed 運算式；印出副本路徑
  local f=$work/$2
  sed -E "$3" "$root/$1" >"$f" || exit 1
  cmp -s "$root/$1" "$f" && { echo "停止：$2 的 sed 沒有改到任何東西（$3）" >&2; exit 1; }
  echo "$f"
}
chk() { env MR_DOCKERFILE="${1:-$root/Dockerfile}" MR_IMAGE_WORKFLOW="${2:-$root/.github/workflows/image.yml}" "$here/check-versions.sh"; }

expect 0 "目前的 repo：兩個新來源都對得上" chk

f=$(variant Dockerfile go-old 's/(golang:)[0-9.]+/\11.0.0/') || exit 1
expect_out 1 "Dockerfile 的 golang 映像落後 references：要失敗並點名" "不一致  Dockerfile 的 golang 映像" chk "$f"
f=$(variant Dockerfile node-old 's/(node:)[0-9.]+/\11.0.0/') || exit 1
expect_out 1 "Dockerfile 的 node 映像落後 references：要失敗並點名" "不一致  Dockerfile 的 node 映像" chk "$f"
f=$(variant Dockerfile go-renamed 's/^ARG GO_IMAGE=/ARG BUILDER_IMAGE=/') || exit 1
expect_out 1 "Dockerfile 的 GO_IMAGE 改名、讀不到版本：要失敗，不能當成「還沒有」略過" "讀不到" chk "$f"
f=$(variant Dockerfile runtime-unpinned 's/^(ARG RUNTIME_IMAGE=[^@]*)@sha256:[0-9a-f]{64}$/\1/') || exit 1
expect_out 1 "Dockerfile 的基底映像沒釘摘要：要失敗並點名" "基底映像沒釘摘要" chk "$f"
f=$(variant Dockerfile go-unregistered 's/^(ARG GO_IMAGE=[^@]*@sha256:)[0-9a-f]{64}$/\1'"$(printf 'f%.0s' {1..64})"'/') || exit 1
expect_out 1 "Dockerfile 的摘要沒登記在 references：要失敗並點名" "沒登記映像摘要 sha256:ffff" chk "$f"
# 目前的 Dockerfile 釘的 golang 摘要以數字開頭（6c84…），第一案通過就代表版本仍取 tag 那段，不會被摘要裡的數字騙走。

f=$(variant .github/workflows/image.yml wf-go 's/(GO_VERSION: ")[0-9.]+/\11.0.0/') || exit 1
expect_out 1 "image.yml 的 GO_VERSION 落後：要失敗並點名" "不一致  image.yml GO_VERSION" chk "" "$f"
f=$(variant .github/workflows/image.yml wf-node 's/(NODE_VERSION: ")[0-9.]+/\11.0.0/') || exit 1
expect_out 1 "image.yml 的 NODE_VERSION 落後：要失敗並點名" "不一致  image.yml NODE_VERSION" chk "" "$f"

f=$(variant .github/workflows/image.yml wf-unpinned-image 's#(docker\.io/library/caddy:[0-9.]+)@sha256:[0-9a-f]{64}#\1#') || exit 1
expect_out 1 "image.yml 直接拉的映像沒釘摘要：要失敗並點名" "部署 workflow 裡沒釘摘要的映像" chk "" "$f"

finish check-versions.test
