# 把劇本（已由 yq 轉成 JSON）展開成一款遊戲的計畫檔（格式見 README.md）。
# 用法：jq --arg game <遊戲> --arg sha <劇本 sha256> --argjson gi <遊戲序號> -f plan.jq <劇本.json>
# 族群照 share 分配 bot 數（最大餘數法，同分照族群在劇本裡的順序）；每個 bot 帶族群共通的網路、惡意行為與該遊戲的玩法。
# 種子 = 劇本種子 × 1000 + 遊戲序號 × 100 + bot 序號：同一份劇本每次展開出一樣的計畫。
# 這裡只檢查劇本層的結構；玩法參數由各遊戲的驅動讀計畫檔時檢查（它才知道規則）。
def fail(msg): error("劇本：" + msg);
def need(cond; msg): if cond then . else fail(msg) end;

. as $s
| need($s.version == 1; "version 要是 1（現在是 \($s.version)）")
| need(($s.name | type) == "string" and ($s.name | length) > 0; "要有 name")
| need(($s.seed | type) == "number" and $s.seed >= 0 and $s.seed < 9000000000; "seed 要是 0 到 90 億之間的整數")
| need(($s.populations | type) == "object" and ($s.populations | length) > 0; "要有 populations")
| ($s.populations | keys_unsorted) as $pops
| need(all($pops[]; test("^[a-z]+$")); "族群名稱只能用小寫英文字母")
| ([$s.populations[].share] | add) as $total
| need(all($s.populations[]; (.share | type) == "number" and .share >= 0); "每個族群都要有 share（不小於 0）")
| need($total == 100; "populations 的 share 加總要是 100（現在是 \($total)）")
| need($s.games[$game] != null; "沒有遊戲 \($game)")
| $s.games[$game] as $g
| ($g.bots // 0) as $n
| need(($n | type) == "number" and $n >= 1 and $n == ($n | floor); "\($game).bots 要是正整數")
| ($pops | map(select($g.play[.] == null))) as $missing
| need(($missing | length) == 0; "\($game).play 缺族群 \($missing | join("、"))")
| need(all($s.populations[]; .share == (.share | floor)); "share 要是整數")
# 用整數算餘數：浮點的 5.6 和 1.6 小數部分不相等，同分會排錯順序。
| [$pops | to_entries[] | {i: .key, p: .value, q: ($n * $s.populations[.value].share)} | .base = ((.q - (.q % 100)) / 100) | .rem = (.q % 100)] as $alloc
| ($n - ([$alloc[].base] | add)) as $left
| ($alloc | sort_by(-.rem, .i) | .[:$left] | map(.p)) as $extra
| [$alloc[] | .p as $p | range(.base + (if ($extra | index([$p])) then 1 else 0 end)) | {p: $p, k: (. + 1)}] as $bots
| {
    plan: 1,
    game: $game,
    scenario: $s.name,
    scenario_sha256: $sha,
    duration: ($g.duration // $s.duration),
    bots: [
      $bots | to_entries[] | .key as $i | .value as $b | $s.populations[$b.p] as $pop
      | {
          name: "gd-\($b.p)-\($b.k)",
          population: $b.p,
          seed: ($s.seed * 1000 + $gi * 100 + $i + 1),
          play: $g.play[$b.p],
          network: ($pop.network // {})
        }
      + (if $pop.malicious then {malicious: $pop.malicious} else {} end)
    ]
  }
