#!/usr/bin/env bash
# 把要印進公開執行紀錄的外部輸出（主機端的標準輸出與錯誤輸出、aws CLI 的錯誤）先遮蔽再印（#114 P-15、#63）。
# 公開 repo 的 Actions 紀錄任何人都看得到；部署失敗時平台把單元最後幾十行日誌寫進錯誤輸出，接上資料庫後可能帶連線字串。
# 用法：redact.sh < 輸入 > 輸出。沒有秘密的內容逐位元組原樣輸出（含結尾換行），部署後檢查讀的 MemAvailable 那行不受影響。
#
# 遮掉的東西（依序套用；回歸測試在 deploy/ci/ci.test.sh「遮蔽」）：
#   1. 私鑰區塊：BEGIN 與 END 之間整段（沒有 END 就遮到結尾）。
#   2. 網址的使用者欄：scheme://<帳號:密碼>@ 整段換成 ***，到同一串（不含空白）裡最後一個 @ 為止，所以密碼沒照規定編碼、
#      含 @ / ' " < > 也遮得到（' 在 RFC 3986 是合法的使用者欄字元）；postgres://、postgresql://、redis://、https:// 都一樣。
#      沒寫 scheme 的「帳號:密碼@主機」也遮（前面緊接 / 的不算：映像的「名稱:標籤@摘要」照原樣）。
#   3. ARN 裡的 12 位帳號編號（憲法第 15 條：識別資訊不進公開紀錄）。
#   4. 已知的權杖樣式：AWS 存取金鑰 ID、GitHub 權杖、Anthropic 金鑰、JWT、Slack 權杖。
#   5. Authorization 標頭的值（認得的認證方式名稱保留，例如 Bearer）與 Bearer 後面的憑證。
#   6. key=value、key: value 形式，鍵名含 password、passwd、pwd、secret、token、api key、access key、private key、credential，
#      或整個詞是 pass（DB_PASS、PASS；bypass、passport 不算）。不分大小寫；涵蓋 libpq 的 password=…、PGPASSWORD=…、
#      JSON 的 "password": "…"、quadlet 的 Secret=…。
#   5、6 的值：帶引號時遮到對應的結尾引號（認得反斜線跳脫的引號）；沒帶引號時遮到空白為止（反斜線跳脫的空白算值的一部分），
#   分號、逗號、& 都不當結尾（資安快審 #124 第一輪：原本在這些字元停下，後半段原樣印出）。
# 單行 JSON 日誌（#124 第二輪：原本遮過頭，主機名與後面的欄位整段被吃掉）：網址的使用者欄不跨過欄位分隔（沒跳脫的
#   雙引號後面接 , } ]），沒引號的值（數字、null）遇到 ," 或收尾的 } 停；遮的仍是同一欄裡的秘密。
#   映像的「名稱:標籤@sha256:…」與 Go 測試輸出的「--- PASS: Test…」不當成帳密。後者只認整段形狀（大寫 PASS、
#   後面接 Test、Example、Benchmark、Fuzz 開頭的測試名稱）：#134 第三輪，例外原本放過「--- 」後面的任何鍵，秘密整段外洩。
# 不涵蓋：值寫在下一行的（YAML 的 password: | 區塊寫法）、帶引號的值後面緊接的字（password="a"b 的 b）、
#   沒引號的值裡出現 ," 之後的字、任意格式的秘密。
# 寧可多遮：遮過頭只是紀錄少一點線索，少遮就是秘密進了公開紀錄。網址路徑裡有 @ 時，會連主機名一起遮。
# 失敗時（沒有 jq、規則寫錯）什麼都不輸出、結束碼 1：遮不了就不印，不退回原文。
# 用 jq 的正規表示式（Oniguruma）：macOS 與 Linux 的 sed、awk 正規表示式不一致，jq 是每台都有的基本套件。
set -uo pipefail
# 用內建的 read 讀規則（不靠 cat）：PATH 上只剩 bash 時，也是在 jq 那一步明確失敗。
IFS= read -r -d '' prog <<'JQ'
# 值：雙引號或單引號包住（認得反斜線跳脫），或不帶引號、到空白為止（反斜線跳脫的字元算在值裡）。
# 沒引號的值另外在單行 JSON 的欄位分隔停：逗號後面緊接雙引號（,"）、右大括號後面是空白、逗號、括號或結尾。
def val: "(?:\"(?:[^\"\\\\\\n]|\\\\.)*\"|'(?:[^'\\\\\\n]|\\\\.)*'|(?:[^\\s\\\\,}]|\\\\.|,(?!\")|\\}(?![\\s,}\\]]|\\z))+)";
# 網址的使用者欄：同一串裡的任何字，但不跨過單行 JSON 的欄位分隔（沒跳脫的雙引號後面接 , } ]）
def userinfo: "(?:[^\\s\"\\\\]|\\\\.|\"(?![,}\\]]))";
gsub("(?<b>-----BEGIN[ A-Z0-9_-]*PRIVATE KEY(?: BLOCK)?-----)[\\s\\S]*?(?<e>-----END[ A-Z0-9_-]*PRIVATE KEY(?: BLOCK)?-----|\\z)"; "\(.b)***\(.e // "")")
| gsub("(?<s>\\b[A-Za-z][A-Za-z0-9+.-]*://)" + userinfo + "*@"; "\(.s)***@")
| gsub("(?<![A-Za-z0-9._%+/:-])[A-Za-z0-9._%+-]+:(?:(?!/)" + userinfo + ")+@(?!sha(?:256|384|512):)(?=[A-Za-z0-9])"; "***@")
| gsub("(?<p>\\barn:aws[a-z-]*:[a-z0-9-]*:[a-z0-9-]*:)[0-9]{12}"; "\(.p)***")
| gsub("\\b(?:AKIA|ASIA)[A-Z0-9]{16}\\b"; "***")
| gsub("\\bgh[pousr]_[A-Za-z0-9]{20,}"; "***")
| gsub("\\bgithub_pat_[A-Za-z0-9_]{20,}"; "***")
| gsub("\\bsk-ant-[A-Za-z0-9_-]{8,}"; "***")
| gsub("\\beyJ[A-Za-z0-9_-]+\\.eyJ[A-Za-z0-9_-]+\\.[A-Za-z0-9_-]*"; "***")
| gsub("\\bxox[abposr]-[A-Za-z0-9-]{10,}"; "***")
| gsub("(?i)(?<k>\\bauthorization[\"']?[ \\t]*[:=][ \\t]*(?:(?:bearer|basic|token|digest|negotiate|ntlm|aws4-hmac-sha256)[ \\t]+)?)" + val; "\(.k)***")
| gsub("(?i)(?<k>\\bbearer[ \\t]+)[^\\s\"']{8,}"; "\(.k)***")
| gsub("(?i)(?<k>(?!(?<=--- )(?-i:PASS: (?:Test|Example|Benchmark|Fuzz)))\\b[A-Za-z0-9_.-]*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|credential|(?<![A-Za-z0-9])pass(?![A-Za-z]))[A-Za-z0-9_.-]*[\"']?[ \\t]*[:=][ \\t]*)" + val; "\(.k)***")
| . + "x"
JQ
# 結尾加一個 x 再去掉：命令替換會吃掉結尾換行，原樣輸出要保留它；jq 失敗時 out 是空的，什麼都不印。
out=$(jq -Rsj "$prog") || { echo "redact.sh：遮蔽失敗，不印原文" >&2; exit 1; }
[[ $out == *x ]] || { echo "redact.sh：遮蔽的輸出不完整，不印原文" >&2; exit 1; }
printf '%s' "${out%x}"
