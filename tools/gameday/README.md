# 演練（gameday）

一行指令讓劇本裡的每款遊戲同時上一批 bot，跑完後拿每個 bot 自己記的總帳和伺服器的帳逐筆對：差額要 0、重複結算要 0。

```bash
make gameday TARGET=local                                   # 預設劇本 scenarios/default.yaml
make gameday TARGET=local SCENARIO=tools/gameday/scenarios/x.yaml PORT_OFFSET=61
```

最後一行是判定：`gameday：對帳通過（…）` 回 0；`gameday：對帳沒過（…）` 回 1，上面印每款遊戲的判定與最多五個例子。
本機的數字只用來對帳，**不進 README 的指標表**（憲法第 8 條）：結果檔的 `env.instance_type` 是空的，`check-metrics-table` 會擋。
雲端臨時機器上的演練走 `gameday.yml`（另一個 PR）。

## 檔案

| 路徑 | 內容 |
|---|---|
| `run.sh` | 編排：建置、展開計畫檔、起伺服器、同時跑各遊戲的驅動、合併結果 |
| `plan.jq` | 劇本 → 一款遊戲的計畫檔（測試：`scripts/gameday-plan.test.sh`） |
| `scenarios/*.yaml` | 劇本 |
| `games/<id>/internal/gameday/` | 各遊戲的驅動與對帳（`bot gameday` 子指令）；協定是各遊戲自己的，所以驅動放在遊戲裡 |

輸出在 `bin/gameday/<UTC 時間>/`（不進 git）：`scenario.yaml`、`<遊戲>-plan.json`、`<遊戲>-server.log`、`<遊戲>-bot.log`、`<遊戲>-result.json`、合併的 `result.json`。

## 劇本（YAML，version 1）

```yaml
version: 1
name: default            # 進結果檔
seed: 20261209           # 0–90 億；bot 的種子由它推出，同一份劇本每次展開一樣
duration: 2m             # 開新局的時間；之後等手上的局打完、帳落定
populations:             # 族群：share 是佔比（整數百分比，加總 100）
  flaky:
    share: 15
    network: { send_delay_ms: [80, 400], reconnect_every: 20s }   # 上行延遲、自己斷線重連的平均間隔（0.5–1.5 倍）
  malicious:
    share: 10
    malicious: { every: 4s }   # 每隔多久送一次不合法輸入
games:
  <遊戲 id>:
    bots: 16
    duration: 1m         # 選填，蓋掉上面的
    play: { <族群>: { 該遊戲的玩法參數 } }   # 每個族群都要有
```

每款遊戲的 bot 數照 share 分配（最大餘數法，用整數算；同分照族群在劇本裡的順序）。名稱是 `gd-<族群>-<序號>`。
預設劇本的五個族群：休閒 casual、一般 normal、大戶 whale、網路不穩 flaky、惡意 malicious；各遊戲的玩法參數寫在劇本的註解裡。

### 各遊戲的玩法參數與不合法輸入

| 遊戲 | play | attacks（惡意族群輪流送） |
|---|---|---|
| memory-rush | `bet`（1、2、5）、`min_gap`／`max_gap`（兩發之間的 tick，20 tick = 1 秒，下限是冷卻 4） | `invalid_bet`、`bad_angle`、`stale_seq`、`garbage` |
| baccarat | `bet_chance`（%）、`bets_per_round` [下限, 上限]、`stake_units` [下限, 上限]（押注單位 20 分）、`areas`（各區機率 %，加總 100） | `bad_amount`、`over_limit`、`bad_area`、`wrong_round`、`dup_bet_id`、`garbage` |
| slots | `title`（款式 id，省略用第一款）、`line_bets`（要在款式的線注選項裡；付不起就改押較小的，都付不起就不再轉）、`gap_ms` [下限, 上限]（兩局之間的毫秒，下限 250） | `bad_line_bet`、`bad_round_id`、`bad_commit`、`conflict`、`replay`、`unseen`、`garbage`、`trimmed_replay` |

`garbage` 送解不開的位元組：伺服器要關線（4003），bot 重連後照常玩。其他的要被拒；被接受就算對帳沒過。
老虎機的 `replay` 原樣重送上一局，規格是拿回同一個結果、不再結算（算在 `rejected`），拿到不同的結果算被接受；
`trimmed_replay` 原樣重送 50 局以前的局號（記憶體儲存只留最近 50 局的紀錄），規格是 `ROUND_ID_CONFLICT`，拿到結果就算被接受。
它要等 bot 累積超過 50 局才送得出去，所以惡意族群轉得快，並把它排在最後；`unseen` 接在一局拿到結果、還沒確認的時候送。
拒絕的理由和規格不同時記成 bot 錯誤（對帳沒過）。

## 計畫檔（JSON，plan 1）

`plan.jq` 的輸出、驅動的輸入：`{plan, game, scenario, scenario_sha256, duration, bots: [{name, population, seed, play, network, malicious?}]}`。
驅動用 `bot gameday --check --plan <檔>` 檢查玩法參數（它才知道規則），`run.sh` 在起伺服器之前每款都先檢查一次。

## 怎麼對帳

| 遊戲 | 伺服器那一側 | 一列是什麼 |
|---|---|---|
| memory-rush | PostgreSQL `match_players`（伺服器每局結束後非同步落庫；驅動等到列出現，最多 30 秒） | 一個 bot 在一局的座位：籌碼、押注、派彩、座位號都要相等；同一個 bot 同一局有兩列算重複結算 |
| baccarat | 協定的每一筆回報與伺服器 JSON 日誌（帳本在伺服器記憶體裡；arcadeops 的統計介面合併後改讀它） | 每一注：bot 用開局承諾驗種子（開局與快照都沒帶承諾的局算對不上）、用公開種子自己算勝方與應拿回的分，和伺服器回報的比；每次回報的餘額（接受下注、個人結算、重連快照）都和 bot 的帳比；最後重連一次讀帳本的餘額；每一局伺服器日誌記的注數等於所有 bot 被接受的注數 |
| slots | 協定的每一筆回報與局紀錄（帳本在伺服器記憶體裡，每局不寫日誌） | 每一局：結算前餘額等於 bot 的帳、總押注是線注 × 線數、贏分明細加總（基本局、追加流程的每一轉、收集條滿格的付出）等於總贏分、結算後 = 前 − 押 + 贏、序號接著同一個種子期的上一局（缺號就是伺服器結算了 bot 不知道的局）、玩家種子是 bot 啟用這一期時送的那一個（game-rules §2.3 第 3 點）；重連與結束時的餘額與已啟用的種子期；結束時讀每個 bot 最近 50 局的局紀錄逐欄比對（更早的只剩加總，由逐局的餘額接續與序號連號涵蓋），再換一次種子讓伺服器揭露種子，每一局重算停點、盤面與贏分（局紀錄帶著已結束種子期的種子時也拿來驗算；還在用的那一期（伺服器最近一次說的已啟用種子期）帶了種子是揭露前外洩，記一列、不拿來驗算；同一期前後拿來驗算的種子不一樣也記一列）。重算不符的差額是紀錄與重算的總押注、總贏分之差 |

memory-rush 的快照：第一條連線的第一則要是開局的帳（籌碼 1,000、押注 0、派彩 0、沒有子彈）；
同一條連線上的定期快照（每 20 tick，緊接在同一 tick 的 Frame 之後）逐則和 bot 照事件記的帳比，
有差就算對不上（`snapshot_rebases`，必須是 0；`snapshot_checks` 是比過的則數），記差額後才改用快照的數字。
只有重連後新連線的第一則可以補上斷線期間的帳（`gap_rebases`）。每一列另外查守恆（game-rules §10 定理 1 的每座位版本）：
籌碼 + 在途押注 + 已結算押注 − 派彩 = 1,000，bot 的列與伺服器的列各自查（`unconserved_rows`）。守恆只抓得到不守恆的錯；伺服器一致多付（事件、快照、落庫全照多付記）仍然守恆，搶記憶體這邊抓不到，要依規則重算每一發的派彩，還沒做。

斷線期間的帳：百家樂以快照裡的注與上一局結果補上（`gap_rebases`）；連線沒斷，卻沒收到接受回覆、到個人結算才看到的注，
記回覆遺失（`lost_replies`），不算補帳。老虎機以重連時伺服器附的未確認局補上（就是斷線前送出的那一局；沒有就以同一個局號重送，伺服器只結算一次）；
連線沒斷、等到上限（10 秒）也沒有這一局的結果，記回覆遺失（`lost_replies`），重連後照樣補上。補上的帳之後照常比對。
老虎機的差額只算積分；局號、線注、承諾、玩家種子、序號對不上記成對不上的列，不加差額。
同一局號重送拿回不同的結果是重複結算；局紀錄或未確認的局和當初回的結果不同是紀錄對不上（算列，差額取積分欄位裡差最多的那一個）。
伺服器日誌裡的錯誤（ERROR）照訊息計數，有就不算通過。

## 結果檔

每款遊戲一份（schema 1），`run.sh` 合併成 `result.json`：

```text
{
  schema: 1, kind: "gameday", target: "local",
  scenario: {name, path, sha256},
  env: {instance_type, target, os, arch, cpu, cores, go, commit, command, started_at, ended_at},
  games: {<遊戲>: {
    game, scenario, scenario_sha256, server_source, started_at, ended_at, bots, populations, rounds,
    rows, mismatched_rows, diff_points, duplicate_settlements, missing_on_server, missing_on_bot, unverified_rows, gap_rebases,
    snapshot_rebases, snapshot_checks, unconserved_rows（memory-rush）, lost_replies（百家樂、老虎機）,
    wagered, returned, rtp,
    malicious: {sent, rejected, closed, accepted, unanswered, kinds},
    reconnects, ack_ms: {n, p50, p99, max}, errors, examples, ok, verdict,
    driver_exit, server_exit }},
  totals: {rows, mismatched_rows, diff_points, duplicate_settlements, missing_on_server, missing_on_bot, unverified_rows,
           unconserved_rows, snapshot_rebases, lost_replies, malicious_accepted, errors, bad_exits},
  ok
}
```

一款遊戲通過 = 對過的列大於 0，且 `mismatched_rows`、`diff_points`、`duplicate_settlements`、`missing_on_server`、`missing_on_bot`、`unverified_rows`、
`malicious.accepted` 都是 0、沒有錯誤；有的遊戲另外要 `snapshot_rebases`、`unconserved_rows`、`lost_replies` 是 0。
每一條都有表格測試釘住（各款 `result_test.go`）。`totals.errors` 是各款錯誤（bot 與伺服器日誌）的次數加總，`bad_exits` 是驅動或伺服器結束碼不是 0 的款數；
沒過時最後一行列出每一種問題的數量。整體通過 = 每款都通過，驅動與伺服器的結束碼都是 0。
`ack_ms` 是 bot 送出到伺服器回覆的時間（memory-rush：開火到 BulletFired 或 FireRejected；百家樂：下注到 BetAccepted 或 BetRejected；老虎機：開局到 SpinResult 或 Rejected，重送的不算；三款都從訊息寫出之後起算，不含網路不穩族群自己加的延遲），本機量的不代表雲端。

## 新增一款遊戲

1. 在 `games/<id>/internal/gameday/` 寫驅動：讀計畫檔、每個 bot 自己記帳、和伺服器的帳逐筆對，輸出上面的結果格式；`cmd/bot` 加 `gameday` 子指令（`--plan`、`--base`、`--server-log`、`--out`、`--check`）。
2. 劇本的 `games` 加一段。`run.sh` 不用改。

三款的驅動目前各有一份計畫、結果與亂數的程式（ADR-0001：先在各款做出可用版本，之後一次抽到 `platform/`）。
