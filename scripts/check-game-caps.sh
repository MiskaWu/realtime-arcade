#!/usr/bin/env bash
# 每款遊戲 games/<id>/game.mk 的 CAPS_<id>（sim botai web py golden e2e sqlc buf server）要和目錄樹對得上（lessons L-031、L-035）。
# Makefile 只走訪宣告了能力的層；漏宣告時那一層什麼都不做、結束碼是 0，是安靜的綠燈。所以兩個方向都擋：
#   有標誌檔卻沒宣告 → 該層被略過；宣告了卻沒有標誌檔 → 該層對空氣跑。
# 判斷不在這支腳本裡：守門寫在根 Makefile，每一次 make 解析時都跑，核對的就是各層即將走訪的 GAMES_<能力>
# （標誌檔對照表也在那裡）。這支腳本只是用乾淨的環境叫 make 跑一次 caps-check，把結果印出來，給 CI 與 make check-governance 用。
# 沒有 game.mk 的遊戲（只有規格）不能有任何標誌檔。CHECK_ROOT 指定 repo 根目錄（腳本測試用，裡面要有一份 Makefile）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
if ! command -v make >/dev/null 2>&1; then
  echo "找不到 make，無法確認能力宣告（macOS 內建；Linux 用套件管理器裝 make）"
  exit 1
fi
[[ -f Makefile ]] || { echo "$root 沒有 Makefile，無法確認能力宣告"; exit 1; }
dirs=0
for d in games/*/; do [[ -d $d ]] && dirs=$((dirs + 1)); done
[[ $dirs -gt 0 ]] || { echo "$root 底下沒有 games/*/，沒有東西可檢查"; exit 1; }

# 外層 make 的旗標、GAME（指定一款會只檢查那一款）、MAKEFILES 都清掉，免得改變 make 讀到的東西。
out=$(env -u GAME -u MAKEFLAGS -u MAKELEVEL -u MFLAGS -u GNUMAKEFLAGS -u MAKEFILES make -s -f Makefile caps-check 2>&1)
rc=$?
if ((rc == 0)); then
  # 嚴格比對：成功時只能有守門印的那一行，而且款數要等於目錄樹裡的遊戲數（game.mk 不能把「該檢查幾款」改成 0 或更少）
  if [[ $out == "遊戲能力宣告：${dirs} 款都和目錄樹一致" ]]; then
    echo "$out"
    exit 0
  fi
  echo "make 成功了，但輸出不是預期的那一行（game.mk 在解析時印了東西？），不採信："
  sed 's/^/  /' <<<"$out"
  exit 1
fi
if [[ $out == *"能力宣告不一致："* ]]; then
  body=${out#*能力宣告不一致：}
  body=${body%%.  Stop.*}
  body=${body//；/$'\n'}
  sed -e 's/^[[:space:]]*//' -e '/^$/d' <<<"$body"
else
  echo "games/*/game.mk 讓 make 讀不了（語法或 include 錯誤），無法確認能力宣告："
  tail -n 5 <<<"$out" | sed 's/^/  /'
fi
exit 1
