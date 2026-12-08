# 日期檢查，純 bash（BSD 與 GNU 的 date 參數不同，不靠 date 指令）。用法：source scripts/lib/date.sh
# valid_ymd <字串>：YYYY-MM-DD 而且真的有這一天（月 1–12、日不超過該月的天數、閏年的 2/29 才合法）就回 0。
valid_ymd() {
  [[ ${1:-} =~ ^([0-9]{4})-([0-9]{2})-([0-9]{2})$ ]] || return 1
  local y=$((10#${BASH_REMATCH[1]})) m=$((10#${BASH_REMATCH[2]})) d=$((10#${BASH_REMATCH[3]})) max
  ((y >= 1 && m >= 1 && m <= 12 && d >= 1)) || return 1
  case $m in
    4 | 6 | 9 | 11) max=30 ;;
    2) if ((y % 4 == 0 && (y % 100 != 0 || y % 400 == 0))); then max=29; else max=28; fi ;;
    *) max=31 ;;
  esac
  ((d <= max))
}
