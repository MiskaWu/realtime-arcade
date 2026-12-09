# 演練（gameday）

一行指令讓劇本裡的每款遊戲同時上一批 bot，跑完後拿每個 bot 自己記的總帳和伺服器的帳逐筆對：差額要 0、重複結算要 0。

```bash
make gameday TARGET=local                                   # 預設劇本 scenarios/default.yaml
make gameday TARGET=local SCENARIO=tools/gameday/scenarios/x.yaml PORT_OFFSET=61
```

最後一行是判定：`gameday：對帳通過（…）` 回 0；`gameday：對帳沒過（…）` 回 1，上面印每款遊戲的判定與最多五個例子。
本機的數字只用來對帳，**不進 README 的指標表**（憲法第 8 條）：結果檔的 `env.instance_type` 是空的，`check-metrics-table` 會擋。
同一台有別的 worktree 也在跑測試時加 `PORT_OFFSET`：本機資料庫照它分開，共用時別人的測試會在演練中途清掉玩家資料，搶記憶體的對局寫不進去（外鍵錯誤），對帳就會「伺服器少記」。
雲端臨時機器上的演練走 `gameday.yml`，見「雲端」。

## 檔案

| 路徑 | 內容 |
|---|---|
| `run.sh` | 本機的入口：依序跑下面三段 |
| `prepare.sh` | 準備：建置各遊戲的伺服器與 bot、展開計畫檔、驅動先檢查參數，打成演練包（雲端交叉編譯成 linux/arm64） |
| `execute.sh` | 執行：照演練包起伺服器（只綁 127.0.0.1）、同時跑各遊戲的驅動、收結果；只用 bash 與 coreutils，臨時機器上也能跑 |
| `merge.sh` | 合併：每款結果合成 `result.json`、印判定；機型只從機器自己寫的 `host.env` 讀 |
| `cloud/` | 雲端：`drill.sh`（CI 上的主流程）、`teardown.sh`（關機器）、`tenants.sh`（其他租戶健康）；機器上跑的 `guard.sh`、`server.sh`、`ladder.sh`、`lib.sh`（測試：`scripts/gameday-cloud.test.sh`） |
| `plan.jq` | 劇本 → 一款遊戲的計畫檔（測試：`scripts/gameday-plan.test.sh`） |
| `scenarios/*.yaml` | 劇本 |
| `games/<id>/internal/gameday/` | 各遊戲的驅動與對帳（`bot gameday` 子指令）；協定是各遊戲自己的，所以驅動放在遊戲裡 |

本機的演練包在 `bin/gameday/bundle/`（每次重建），輸出在 `bin/gameday/<UTC 時間>/`（都不進 git）：`scenario.yaml`、`plans/<遊戲>.json`、`<遊戲>-server.log`、`<遊戲>-bot.log`、`<遊戲>-result.json`、
`exits.txt`（驅動與伺服器的結束碼）、`host.env`、`times.env`、合併的 `result.json`。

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
驅動用 `bot gameday --check --plan <檔>` 檢查玩法參數（它才知道規則），`prepare.sh` 打包時每款都先檢查一次（交叉編譯時另建一份本機的 bot 來檢查）。

## 怎麼對帳

| 遊戲 | 伺服器那一側 | 一列是什麼 |
|---|---|---|
| memory-rush | PostgreSQL `match_players`（伺服器每局結束後非同步落庫；驅動等到列出現，最多 30 秒） | 一個 bot 在一局的座位：籌碼、押注、派彩、座位號都要相等；同一個 bot 同一局有兩列算重複結算 |
| baccarat | 協定的每一筆回報與伺服器 JSON 日誌（帳本在伺服器記憶體裡；arcadeops 的統計介面合併後改讀它） | 每一注：bot 用開局承諾驗種子、用公開種子自己算勝方與應拿回的分，和伺服器回報的比；每次回報的餘額（接受下注、個人結算、重連快照）都和 bot 的帳比；最後重連一次讀帳本的餘額；每一局伺服器日誌記的注數等於所有 bot 被接受的注數 |
| slots | 協定的每一筆回報與局紀錄（帳本在伺服器記憶體裡，每局不寫日誌） | 每一局：結算前餘額等於 bot 的帳、總押注是線注 × 線數、各線贏分加總等於總贏分、結算後 = 前 − 押 + 贏、序號接著同一個種子期的上一局（缺號就是伺服器結算了 bot 不知道的局）；重連與結束時的餘額；結束時讀每個 bot 最近 50 局的局紀錄逐欄比對（更早的只剩加總，由逐局的餘額接續與序號連號涵蓋），再換一次種子讓伺服器揭露種子，每一局重算停點、盤面與贏分 |

斷線期間的帳：memory-rush 以重連快照補上（記 `gap_rebases`），百家樂以快照裡的注與上一局結果補上，
老虎機以重連時伺服器附的未確認局補上（就是斷線前送出的那一局；沒有就以同一個局號重送，伺服器只結算一次）。補上的帳之後照常比對。
伺服器日誌裡的錯誤（ERROR）照訊息計數，有就不算通過。

## 結果檔

每款遊戲一份（schema 1），`merge.sh` 合併成 `result.json`：

```text
{
  schema: 1, kind: "gameday", target: "local" | "cloud",
  scenario: {name, path, sha256},
  env: {instance_type, region, target, os, arch, cpu, cores, go, commit, command, started_at, ended_at},
  games: {<遊戲>: {
    game, scenario, scenario_sha256, server_source, started_at, ended_at, bots, populations, rounds,
    rows, mismatched_rows, diff_points, duplicate_settlements, missing_on_server, missing_on_bot, unverified_rows, gap_rebases,
    wagered, returned, rtp,
    malicious: {sent, rejected, closed, accepted, unanswered, kinds},
    reconnects, ack_ms: {n, p50, p99, max}, errors, examples, ok, verdict,
    driver_exit, server_exit }},
  totals: {rows, mismatched_rows, diff_points, duplicate_settlements, missing_on_server, missing_on_bot, unverified_rows},
  ok
}
```

一款遊戲通過 = 對過的列大於 0，且 `mismatched_rows`、`diff_points`、`duplicate_settlements`、`missing_on_server`、`missing_on_bot`、`unverified_rows`、
`malicious.accepted` 都是 0、沒有錯誤；整體通過 = 每款都通過，驅動與伺服器的結束碼都是 0。
`ack_ms` 是 bot 送出到伺服器回覆的時間（memory-rush：開火到 BulletFired 或 FireRejected；百家樂：下注到 BetAccepted 或 BetRejected；老虎機：開局到 SpinResult 或 Rejected，重送的不算；三款都從訊息寫出之後起算，不含網路不穩族群自己加的延遲），本機量的不代表雲端。

## 雲端

`.github/workflows/gameday.yml`，只能從 `main` 手動觸發（Actions → gameday → Run workflow；輸入劇本與要不要跑容量階梯）。
臨時機器由 aws-infra 準備（`infra/gameday.tf`）：伺服器群組 `arcade-gameday-server`（上限 1 台）、負載群組 `arcade-gameday-load`（上限 2 台），
c7g.large（arm64），Ubuntu 加 podman 與 aws CLI，沒有 Go、沒有 jq；只有同專案的演練機器之間互通，對外只出不進。

1. **prepare**（不拿身分）：`prepare.sh` 交叉編譯 linux/arm64，連 `execute.sh`、`cloud/`、goose 與遷移打成演練包（產物 `gameday-bundle`）。
2. **drill**（扮演 `github-gameday-arcade`）：演練前其他租戶健康（H3）→ `cloud/drill.sh`：
   上傳演練包 → 伺服器 1 台、負載 1 台，等到在服務中、SSM 連得上 → 每台跑 `guard.sh` 確認自關保險 →
   伺服器機跑 `server.sh`（PostgreSQL 容器只綁 127.0.0.1、遷移、`execute.sh`，劇本裡的遊戲全部同時跑、逐筆對帳；H2）→
   跑階梯時伺服器機起搶記憶體（綁私有位址），負載機跑 `bot loadtest`（每階加 25 房、每階 100 秒、tick p99 超過 10 毫秒就停，總長上限 30 分鐘；H1）→
   下載機器上傳的結果，`merge.sh` 以 `TARGET=cloud` 合併判定，階梯結果補上伺服器機的機型 → 演練後其他租戶健康 → 產物 `gameday-result`（90 天）。
3. **cleanup**（不論成敗或取消都跑）：`teardown.sh` 把兩個群組設回 0，等到一台機器都不剩（H4）；等 15 分鐘還有就失敗，摘要列出還在的機器。

### 保險：臨時機器最晚 4 小時內自動終止

| 保險 | 在哪裡 | 值 |
|---|---|---|
| workflow 的等待上限 | `gameday.yml` 的 `timeout-minutes` | prepare 20、drill 120、cleanup 30 分鐘；cleanup 用 `always()` |
| 機器自己關 | aws-infra 的 `gameday-expire.timer` | 開機 `gameday_max_hours`（預設 3，aws-infra 只收 1～4）小時後，每 10 分鐘把所屬群組設回 0 |
| 開跑前確認機器那一半 | `guard.sh`，上限寫死在 `gameday.yml` 的 `MAX_MACHINE_HOURS: "4"`（`drill.sh` 只收 1～4） | 計時器沒在跑、超過上限、開機已超過自關時間，就不演練、直接收尾 |
| 每天歸零 | aws-infra 的排程 | 台北 05:00 把兩個群組設回 0 |

`scripts/gameday-cloud.test.sh` 釘住這些值與流程（替身 aws、systemctl、podman、curl）。

### 費用（推論）

一次演練開 2 台，約 1 小時（開機與 SSM 上線數分鐘、劇本 2 分鐘加收尾、階梯最多 30 分鐘）。
收尾失敗時機器開機 3 小時後自己關；兩道都失敗時，每天 05:00 的排程歸零，最壞 3 台 × 24 小時 = 72 機器小時。
所以每小時時價要超過 US$0.138（= 10 ÷ 72）最壞情況才會破單次 10 美元的上限；c7g.large 的起價是 US$0.0725／時，
台北（ap-east-2）的價目沒查到（docs/references.md §6 第 14 項）。另有每台 16 GB gp3 根碟與少量 S3 存放。第一次演練後用帳單的實際費用取代這段。

### 公開紀錄

repo 是公開的，執行紀錄與產物任何人看得到。角色、儲存桶、租戶網址放 repo secrets（標頭顯示 `***`），帳號編號由換身分的 action 遮蔽；
`drill.sh` 把執行個體 ID 與私有位址加進遮蔽，摘要與結果產物裡的儲存桶、執行個體 ID、私有位址一律換成 `***`；租戶只印序號。

### 第一次跑之前（擁有者）

1. 確認 aws-infra 的 #13 已套用（演練群組、角色、機器的自關計時器）。
2. 加 repo secret `ARCADE_GAMEDAY_ROLE`：aws-infra output `gameday_role_arns["arcade"]`。`DEPLOY_BUCKET`、`TENANT_HEALTH_URLS` 與變數 `AWS_REGION` 沿用部署的（deploy/README.md）。
3. Actions → gameday → Run workflow（`main`）。

### 結果放哪裡

- `drill/result.json`：`target` 是 `cloud`、`env.instance_type` 是機器自己查的機型。演練報告只引用這種結果；本機的結果不提交。
- `ladder/<時間>-<commit>.json`：搶記憶體的容量階梯，`env.instance_type` 是伺服器機的機型（`cpu`、`cores`、`os` 是 bot 那台的，同機型）。
  提交到 `games/memory-rush/perf/results/` 後跑 `make perf-report` 更新 README 指標表；`check-metrics-table` 檢查機型與 commit。
- 容量階梯目前只有搶記憶體（只有它有 `bot loadtest`）；劇本對帳涵蓋劇本裡的每款遊戲。

## 新增一款遊戲

1. 在 `games/<id>/internal/gameday/` 寫驅動：讀計畫檔、每個 bot 自己記帳、和伺服器的帳逐筆對，輸出上面的結果格式；`cmd/bot` 加 `gameday` 子指令（`--plan`、`--base`、`--server-log`、`--out`、`--check`）。
2. 劇本的 `games` 加一段。三段腳本與 `gameday.yml` 都不用改；有 `db/migrations` 的遊戲，雲端會連遷移一起跑。

三款的驅動目前各有一份計畫、結果與亂數的程式（ADR-0001：先在各款做出可用版本，之後一次抽到 `platform/`）。
