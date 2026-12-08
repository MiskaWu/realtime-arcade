#!/usr/bin/env bash
# 把建置 job 存下的映像推到倉庫，最後在標準輸出印兩行 tag=… 與 digest=…（直接接 GITHUB_OUTPUT），其餘訊息走標準錯誤。
# 用法：push-image.sh <映像壓縮檔（docker save | gzip）> <倉庫（不帶標籤）> <commit 40 碼> [額外標籤 vX.Y.Z …]
# 前提：已登入倉庫（aws-actions/amazon-ecr-login）。
#
# 標籤：主標籤 sha-<commit 前 7 碼>，正式環境另加 vX.Y.Z。倉庫設定標籤不可覆寫，所以重跑同一個 commit 時（deploy/README.md「重跑」）：
#   - 倉庫已有主標籤：拉下來確認 revision 標籤等於這次的 commit，對就沿用它的摘要、不重推；不對（短 SHA 撞號）就失敗，不覆寫。
#   - 額外標籤已存在：摘要要和主標籤相同，否則失敗；不存在就補推。
#   - 查不出標籤在不在（權限、網路）：失敗，不當成「沒有」去推。
# 只輸出標籤與摘要、不輸出倉庫：倉庫網址含帳號識別碼、在 job 裡被遮蔽，含遮蔽值的 job 輸出會被 GitHub 丟掉；下游 job 自己從 repo secret 組回去。
set -uo pipefail

die() { echo "push-image.sh：$*" >&2; exit 1; }
(($# >= 3)) || die "用法：push-image.sh <映像壓縮檔> <倉庫> <commit> [額外標籤…]"
tar=$1 repo=$2 sha=$3
shift 3
extra=("$@")
[[ -f "$tar" ]] || die "找不到映像壓縮檔：$tar"
[[ "$sha" =~ ^[0-9a-f]{40}$ ]] || die "commit 要是 40 碼十六進位：$sha"
[[ "$repo" =~ ^[a-z0-9][a-z0-9._/-]*$ ]] || die "倉庫要是不帶標籤與摘要的名稱（repo secret）：「$repo」"
# 第一段要是登錄位址（含「.」或「:」的主機名稱）：只填倉庫名稱時 docker 會當成 Docker Hub 的映像去推。
[[ "$repo" == */* && "${repo%%/*}" =~ [.:] ]] || die "倉庫要寫成 <登錄位址>/<名稱>（aws-infra 的 ecr_repositories 給的完整網址）：「$repo」"
for t in "${extra[@]}"; do [[ "$t" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "額外標籤只收 vX.Y.Z：$t"; done
tag=sha-${sha:0:7}
err=$(mktemp) || die "建不了暫存檔"
trap 'rm -f "$err"' EXIT

exists() { # 0 = 倉庫有這個參照、1 = 沒有、2 = 查詢失敗
  docker manifest inspect "$1" >/dev/null 2>"$err" && return 0
  grep -qiE 'no such manifest|manifest unknown|not found' "$err" && return 1
  cat "$err" >&2
  return 2
}
revision() { docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$1"; }
digest_of() { # 本機映像在這個倉庫的摘要（推送或拉下之後才有）
  docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$1" | grep -F "$repo@" | head -n 1 | sed 's/.*@//'
}

exists "$repo:$tag"
case $? in
  0)
    echo "倉庫已有 $tag：拉下來確認是這個 commit 建的" >&2
    docker pull "$repo:$tag" >&2 || die "拉不下倉庫裡的 $tag"
    got=$(revision "$repo:$tag")
    [[ "$got" == "$sha" ]] || die "倉庫的 $tag 是 commit「$got」建的，不是 $sha（短 SHA 撞號）；不覆寫，請人工處理"
    echo "沿用倉庫裡的 $tag（同一個 commit，不重推）" >&2
    ;;
  1)
    loaded=$(gunzip -c "$tar" | docker load) || die "載入 $tar 失敗"
    src=$(sed -n 's/^Loaded image: //p' <<<"$loaded" | head -n 1)
    [[ -n "$src" ]] || die "載入後找不到映像名稱：$loaded"
    got=$(revision "$src")
    [[ "$got" == "$sha" ]] || die "產物裡的映像是 commit「$got」建的，不是 $sha"
    docker tag "$src" "$repo:$tag" || die "標不上 $tag"
    docker push "$repo:$tag" >&2 || die "推送 $tag 失敗"
    ;;
  *) die "查不出倉庫裡有沒有 $tag（見上面的錯誤）" ;;
esac
digest=$(digest_of "$repo:$tag")
[[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || die "拿不到 $tag 的摘要：「$digest」"

for t in "${extra[@]}"; do
  exists "$repo:$t"
  case $? in
    0)
      docker pull "$repo:$t" >&2 || die "拉不下倉庫裡的 $t"
      [[ "$(digest_of "$repo:$t")" == "$digest" ]] || die "倉庫的 $t 已指向別的映像；不覆寫，請人工處理"
      echo "倉庫已有 $t，和 $tag 是同一份" >&2
      ;;
    1)
      docker tag "$repo:$tag" "$repo:$t" || die "標不上 $t"
      docker push "$repo:$t" >&2 || die "推送 $t 失敗"
      ;;
    *) die "查不出倉庫裡有沒有 $t（見上面的錯誤）" ;;
  esac
done

echo "推送完成：$tag${extra[*]:+ ${extra[*]}} → $digest" >&2
echo "tag=$tag"
echo "digest=$digest"
