#!/usr/bin/env bash
# 映像檢查（驗收 E2）：不以 root 執行、平台對、revision 標籤是這次的 commit（建置指令的 --label 給的）。
# 用法：check-image.sh <映像> <平台，例如 linux/arm64> <commit 40 碼>
# PR 的冒煙、main 的 build-next、上架的 build-prod 都用這一支，三處的判斷不會分岔。
set -uo pipefail

die() { echo "check-image.sh：$*" >&2; exit 1; }
(($# == 3)) || die "用法：check-image.sh <映像> <平台> <commit>"
img=$1 want=$2 sha=$3
[[ "$sha" =~ ^[0-9a-f]{40}$ ]] || die "commit 要是 40 碼十六進位：$sha"

inspect() { docker image inspect --format "$1" "$img"; }
user=$(inspect '{{.Config.User}}') || die "讀不到映像 $img"
plat=$(inspect '{{.Os}}/{{.Architecture}}') || die "讀不到映像 $img 的平台"
rev=$(inspect '{{index .Config.Labels "org.opencontainers.image.revision"}}') || die "讀不到映像 $img 的標籤"
echo "映像 $img：使用者 ${user:-（沒設）}，平台 $plat，revision ${rev:-（沒設）}"

uid=${user%%:*}
[[ -n "$uid" && "$uid" != root && "$uid" != 0 ]] || die "映像以 root 執行（驗收 E2）：使用者「$user」"
[[ "$plat" == "$want" ]] || die "平台是 $plat，要 $want"
[[ "$rev" == "$sha" ]] || die "revision 標籤是「$rev」，不是這次的 commit $sha"
echo "映像檢查通過"
