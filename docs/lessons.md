# Lessons：錯誤 → 規則

同一類錯誤犯第二次，是流程的錯（[CONSTITUTION.md](../CONSTITUTION.md) 第 11 條）。
每遇到一類 bug（包含 AI 代理犯的、審查抓到的、CI 抓到但本該更早抓到的），就在這裡記一筆，並**盡可能**把它變成機器規則。

## 流程

```mermaid
flowchart LR
    A[發現 bug] --> B[寫重現測試，確認失敗]
    B --> C[修正，測試轉綠]
    C --> D{能變成機器規則嗎？}
    D -->|lint 規則| E[改 .golangci.yml / eslint.config.js / depcruise]
    D -->|測試| F[加性質測試 / 黃金重播 / 共用向量]
    D -->|CI 檢查| G[加 scripts/check-*.sh 與 ci.yml job]
    D -->|hook| H[改 .claude/settings.json 或 lefthook.yml]
    D -->|都不行| I[寫進 AGENTS.md「容易踩的地方」並說明為何無法自動化]
    E & F & G & H & I --> J[在本檔新增條目，狀態標記]
    J --> K["commit：fix: … + Lesson: L-xxx"]
```

在 Claude Code 中用 `/lesson <發生了什麼>` 走這個流程（`.claude/skills/lesson/`）。

**狀態**

| 狀態 | 意義 |
|---|---|
| 已強制 | 有 lint／測試／CI／hook 會擋下同類錯誤；「強制手段」欄必須指向實際存在的檔案與規則名（`scripts/check-lessons.sh` 檢查） |
| 部分強制 | 只擋下部分情況，說明缺口 |
| 僅慣例 | 無法自動化，已寫進 AGENTS.md；說明為什麼 |

**commit 規則**：`fix:` 開頭的 commit 必須有一行 `Lesson: L-xxx`，或 `Lesson: none（理由）`，例如「拼字錯誤」。由 lefthook `commit-msg` 與 CI 檢查。

## 範本

```markdown
### L-000　<一句話描述這一類錯誤>

- 日期：YYYY-MM-DD　發現於：<L0–L6 / 審查代理 / 手動遊玩 / 線上>
- 症狀：<看到什麼>
- 根因：<為什麼會發生，指出是哪一類錯誤，而不只是這一次>
- 為什麼沒有更早被抓到：<哪一層應該抓到但沒抓到>
- 修正：<commit 或 PR>
- 強制手段：<檔案:規則名 或 測試名>
- 狀態：已強制 / 部分強制 / 僅慣例
- 相關：<其他 L-xxx、規格章節>
```

## 條目

### L-001　依記憶寫工具版本與 API，結果與現況不符

- 日期：2026-12-05　發現於：規格撰寫階段的查證
- 症狀：模型記憶中的 TypeScript、Go、Claude Code 設定格式與官方現況不同（例如 TypeScript 7 不含編譯器 API，ESLint 必須另用 6.x；`goroutineleak` profile 在 Go 1.27 已正式可用）。
- 根因：模型知識有截止時間，工具鏈每月都在變。
- 為什麼沒有更早被抓到：當時還沒有任何檢查。
- 修正：建立 [references.md](references.md) 作為唯一來源，未查證項目明列。
- 強制手段：`scripts/check-versions.sh`（CI `l0-static`）比對設定檔釘選版本與 references.md。
- 狀態：部分強制（只能檢查版本號一致，無法檢查「記憶中的 API 用法」；後者靠 L0 型別檢查與 lint 在實作時抓）
- 相關：憲法第 9 條

### L-002　用 perl 正則改 Markdown 表格，把「|」當成分隔符

- 日期：2026-12-05　發現於：手動檢查（代理改完版本表後 grep 結果異常）
- 症狀：`docs/references.md` 每一行開頭都被插入同一段表格列。
- 根因：`s|…\|…|…|` 以 `|` 為分隔符時，樣式裡的 `\|` 只是「跳脫分隔符」，進到正則後是交替運算子 `|`，於是 `^` 單獨成立、每行都命中。凡是內容含分隔符字元的替換都屬於這一類。
- 為什麼沒有更早被抓到：替換指令沒有比對前後差異就接著跑下一步。
- 修正：從上一顆 commit 還原該檔，改用精確字串替換（Claude Code 的 Edit 工具）重做；改完以 `git diff --stat` 確認只動到預期的行。
- 強制手段：無（編輯方式無法機器攔截）
- 狀態：僅慣例（已寫進 AGENTS.md「容易踩的地方」）
- 相關：—

### L-003　用戶端以快照的 last_client_seq 重設序號，重用了還在路上的序號

- 日期：2026-12-05　發現於：L3 整局測試的統計輸出
- 症狀：守規矩的 bot 每局有 7–17 發被判 `STALE_SEQ`。
- 根因：快照描述的是「伺服器處理到這個 tick 為止」的狀態，必然落後於用戶端已送出、還沒被處理的輸入。拿落後的權威值去**覆寫**本地單調遞增的計數器，就會倒退。凡是「本地領先、權威落後」的單調量（序號、預測子彈）都屬於這一類：只能用權威值往上調，不能覆寫。
- 為什麼沒有更早被抓到：bot 單元測試只測單一次決策；整局測試原本只斷言「至少接受一發」，太寬鬆。
- 修正：`botai.Bot.SetSeq` 改成只往上調。
- 強制手段：`games/memory-rush/internal/botai/botai_test.go:TestSetSeqNeverRewinds`；`games/memory-rush/internal/app/round_integration_test.go:TestFourBotsPlayFullRound` 斷言守規矩的用戶端被拒 0 發；前端 `games/memory-rush/web/src/state/predict.test.ts` 的性質測試（快照序號落後本地時下一發仍大於本地最後一發）；Python bot `games/memory-rush/bots/python/tests/test_protocol.py:test_snapshot_never_rewinds_seq`。
- 狀態：已強制（Go、前端、Python 三個用戶端各一條；2026-12-05 各做過突變確認會失敗）
- 相關：netcode §6

### L-004　狀態雜湊含有只經私下訊息改變的欄位，同房其他人的鏡像去同步

- 日期：2026-12-05　發現於：前端代理的 L4 探測（兩頁同房，一頁連發被拒）
- 症狀：A 的開火被拒後，下一份快照時 A 的去同步次數是 0、B 變成 1。
- 根因：被拒的開火也會推進 `last_client_seq`，而這個欄位算在狀態雜湊裡；但 `FireRejected` 只送給開火者，其他用戶端無從得知。雜湊的定義沒有寫明「只涵蓋所有用戶端都能從公開訊息推導的狀態」，於是一個走私下通道的欄位混了進去。同類：任何「只通知部分用戶端」的狀態變化進到共同比對的雜湊或鏡像裡。
- 為什麼沒有更早被抓到：L3 整局測試要求守規矩的 bot 被拒 0 發，L4 四人測試裡也沒有人被拒；兩層測試剛好都避開了被拒的情況。第一次補上被拒的開火時，射手接著又有被接受的開火，其他頁從 `BulletFired` 補上序號、雜湊碰巧對上，突變版照樣通過——要讓被拒之後到下一份快照之間沒有被接受的開火才測得到。
- 修正：雜湊格式由 MRH1 改為 MRH2，拿掉 `last_client_seq`（仍留在 Snapshot 供本人重連對齊）；netcode §7 寫明進雜湊的條件。
- 強制手段：`games/memory-rush/internal/sim/public_trace_test.go:TestRejectedInputsLeaveNoPublicTrace`（每 tick 複製狀態，拿掉被拒輸入後雜湊必須相同）；`games/memory-rush/internal/sim/sim_test.go:FuzzStep` 隨機輸入做同一個比對；`games/memory-rush/web/e2e/four-players.spec.ts` 讓一頁送出被拒的開火、之後一秒半不再開火，四頁去同步仍須為 0。三者都以「把欄位放回雜湊」的突變確認會失敗。
- 狀態：已強制
- 相關：netcode §2、§7；protocol `FireRejected`

### L-005　性質測試用 `-x` 產生負值，x = 0 時得到 -0，解碼回 +0 後比對失敗

- 日期：2026-12-05　發現於：前端 `codec.test.ts` 約五次紅一次
- 症狀：sint32 欄位的編解碼往返測試偶發失敗，期望 `-0`、得到 `0`。
- 根因：JavaScript 的 `-0` 與 `+0` 在 `Object.is`（Vitest 的 `toBe`／`toEqual`）下不相等；protobuf 沒有負零，解碼一定是 `+0`。用 `-x` 產生負數的隨機測試在 x 剛好是 0 時就會紅。
- 修正：產生器改寫成 `0 - x`（x = 0 時得 +0）。
- 強制手段：無法用 lint 精準抓（`-x` 本身合法）；寫進 AGENTS.md「容易踩的地方」。
- 狀態：僅慣例
- 相關：`games/memory-rush/web/src/net/codec.test.ts`

### L-006　壓測端自己的失敗落在量測窗外，結果檔寫成「零錯誤、合格」

- 日期：2026-12-05　發現於：第一次跑 `make verify-l5`，每階目標 25 房，實際只有 3、5 房
- 症狀：bot 一次開 100 個，九成在暖身期內被訪客登入限流（每 IP 每分鐘 10 次）擋下後默默退出；結果檔每階 `session_errors = 0`，房數遠低於目標仍判合格。
- 根因：錯誤計數從暖身結束才開始；合格條件只看 tick p99 與錯誤數，不檢查「負載有沒有真的加上去」，連 tick 沒有樣本（p99 換算成 -1）也算合格。壓測端與受測端的失敗走兩條路，只有後者被看見。
- 修正：錯誤從每階開 bot 之前就算；合格判定收成一個 `judge`，加上「實際房數 ≥ 目標 80%」與「有 tick 樣本」；伺服器的登入上限改成 `MR_GUEST_PER_MIN`，壓測腳本調高。
- 後續（同日第三次 L5）：結果檔的錯誤分類照原始訊息歸類，訊息裡帶每條連線不同的來源埠，同一種「連線被重置」拆成 5 類各 1 筆；截斷訊息時按位元組切，可能切開中文字。改成歸類前把連線位址換成「<位址>」、截斷後丟掉切壞的尾巴。
- 強制手段：`games/memory-rush/internal/loadtest/run_test.go`（假伺服器一律回 429，壓測必須以 `errors` 停下；`TestJudge` 表格釘住各停止原因）；`games/memory-rush/internal/loadtest/run_test.go:TestErrorKindsIgnoreAddresses`（實作前失敗：3 筆歸成 3 類）。
- 狀態：已強制
- 相關：`games/memory-rush/internal/loadtest/loadtest.go`、`scripts/loadtest.sh`、`games/memory-rush/internal/config/config.go`

### L-007　局末送出碰到已關的連線，bot 把正常結束的一局記成失敗

- 日期：2026-12-05　發現於：修好 L-006 後重跑 L5，第二階（第一批 bot 剛打完第一局）出現 9～16 個錯誤
- 症狀：結果檔的錯誤分類全是 `play: ws write: failed to write msg: use of closed network connection`，約 8% 的局；伺服器日誌沒有任何錯誤。Python bot 同樣的情況會丟 `ConnectionClosedOK`，`make bot-py` 冒煙會無故變紅。
- 根因：伺服器送完最後一幀與 RoundResult 就以 1000 關線。bot 還在處理最後一幀、照常送開火或心跳時，讀取端已經收到關線，寫入失敗；bot 把「寫入失敗」直接當成這一局的結果，而不是看伺服器實際送來了什麼。結果由兩條路決定（寫入的錯誤、讀到的結算），先發生的那條贏。
- 修正：寫入失敗後不再送、只把下行讀完；一局算不算正常結束，只看有沒有拿到 RoundResult、關線碼是不是 1000（Go `botclient.PlayOn`、Python `memoryrush_bot.session`）。瀏覽器端送出前本來就檢查 `readyState`，不受影響。
- 強制手段：`games/memory-rush/internal/botclient/botclient_test.go`（假伺服器送完結算就關線、bot 故意在關線後才送，跑 20 次都要正常結束；另一個測試確認以 4008 關線、沒有結算時仍回錯誤）；`games/memory-rush/bots/python/tests/test_session.py`（同樣的情境，用閘門讓關線後的送出每次都發生）。
- 狀態：已強制
- 相關：`games/memory-rush/internal/botclient/botclient.go`、`games/memory-rush/bots/python/memoryrush_bot/session.py`

### L-008　同一套重試規則寫了兩份，房間那份不認主鍵衝突、還擋住關線

- 日期：2026-12-05　發現於：審查代理（runtime 審查，未 commit 的全量審查）
- 症狀：落庫佇列滿時，房間在 actor 裡自己重試同步寫入最多 3 次、每次等 5 秒，期間不關線，重連的玩家拿到結算中的快照卻沒有結算；主鍵衝突（其實已寫入）也照樣重試；全部失敗不計 `mr_persist_failed_total`。
- 根因：重試規則（退避、主鍵衝突視為完成、最後失敗計數）原本只寫在落庫器的非同步路徑，同步路徑由房間另寫一份；兩份各自演化，第二份漏掉了第一份的語意，又把「等資料庫」放到「關線」之前。凡是「同一個規則在兩處各寫一份」都屬於這一類。
- 為什麼沒有更早被抓到：落庫器的測試只走非同步路徑；`games/memory-rush/internal/room` 沒有任何單元測試，佇列滿的分支從沒被執行過。
- 修正：規則收成 `store.Writer.persist` 一處，非同步與同步共用，並加上每次嘗試的等待上限；房間先關線，再把局終結果交給落庫器一次。
- 強制手段：`games/memory-rush/internal/store/writer_test.go:TestSaveNowSharesRetryPolicy`（同步路徑的主鍵衝突、退避、失敗計數）與 `TestWriterAttemptTimeout`（資料庫卡住時每次嘗試會放棄）；`games/memory-rush/internal/room/finish_test.go:TestFinishClosesBeforeSyncPersist`（同步寫入時房間已關線、只交一次、不帶重播）。四者在實作前都失敗過。
- 狀態：已強制
- 相關：backend.md §4、`games/memory-rush/internal/room/room.go` `finish`

### L-009　規格寫「總期限」，實作讓每一步各自計時，加起來超過總期限

- 日期：2026-12-05　發現於：審查代理（runtime 審查）
- 症狀：`MR_SHUTDOWN_TIMEOUT` 預設 120 秒，但等房間就用掉整整 120 秒，之後排空落庫另給 10 秒、關 HTTP 另給 5 秒，強制關房間後的等待沒有期限；逾時也沒記錄還有幾局沒寫進去。部署平台照 120 秒設 kill timeout，會在排空落庫途中把進程殺掉。
- 根因：每一步各自 `context.WithTimeout(背景, 自己的上限)`，沒有一個貫穿全程的期限往下傳。凡是「總預算拆給多個步驟」的情況，各步驟都應從同一個 ctx 衍生、只能縮短不能另起。
- 為什麼沒有更早被抓到：唯一的關機測試走「房間很快打完、資料庫正常」的路，各步驟都遠低於上限。
- 修正：`Serve` 建一個總期限 ctx 傳給 `Shutdown` 與 HTTP 關閉；等房間的期限是「總期限 − 10 秒」；排空落庫從總期限衍生；逾時記錄 `unpersisted`。落庫器 `Close` 之後的 `Enqueue` 改回 false（關機逾時時可能還有房間沒停），不再 panic。
- 強制手段：`games/memory-rush/internal/app/shutdown_integration_test.go:TestShutdownStaysWithinTotalDeadline`（資料庫卡住、局快打完時關機，耗時不得超過總期限）與 `TestShutdownLogsUnpersistedMatches`；`games/memory-rush/internal/store/writer_test.go:TestWriterEnqueueAfterClose`。前兩者實作前失敗（31 秒、沒有欄位），第三者以突變確認會失敗。
- 狀態：已強制
- 相關：backend.md §8

### L-010　便宜的請求換到昂貴的資源，沒有按身分設上限

- 日期：2026-12-05　發現於：審查代理（安全審查）
- 症狀：一個訪客帳號可以反覆呼叫配對，每 3 秒開一間由 bot 補滿的新房；就算配對後從不連線，房間也照樣打滿 90 秒。幾十秒就能把 `MR_MAX_ROOMS` 佔滿，其他人只拿到 `SERVER_BUSY`。
- 根因：配對只檢查「排隊中」有沒有同一位玩家，不檢查他是否已經坐在進行中的房間；房間開局也不要求任何真人真的連上。凡是「一個請求就配置一份長時間資源」的入口，都要回答「同一個身分最多能同時佔幾份、不用就何時收回」。
- 為什麼沒有更早被抓到：L3 測試的玩家都照正常流程配對一次、連上、打完；沒有測試重複配對或配對後不連線。
- 修正：已入座的玩家再配對回原座位（`match.Manager.seated`，以 `Hub.Active` 判斷房間是否還在進行，房間一關線就不算）；WAITING 逾時時若沒有任何真人連上過，房間直接關閉。配對排空另加確認（`Drained`），關機時等房間之前先確定不會再開房。
- 強制手段：`games/memory-rush/internal/match/match_test.go:TestRejoinWhileSeatedReturnsSameSeat`、`TestNoRoomStartsAfterDrained`；`games/memory-rush/internal/room/finish_test.go:TestRoomClosesWhenNoHumanConnects`、`TestFinishClosesBeforeSyncPersist`（同步落庫期間已標成結束）；`games/memory-rush/internal/app/scenarios_integration_test.go:TestRepeatedJoinDoesNotOpenRooms`。前四者實作前失敗過（配對兩條各 30/30）。
- 狀態：部分強制（同一個 IP 可以每分鐘換 10 個訪客帳號，各佔一間有人連線的房；按 IP 限制同時房數列在 roadmap「之後」）
- 相關：protocol §4、game-rules §2

### L-011　驗證對照表寫了測試名，測試本身卻不存在

- 日期：2026-12-05　發現於：審查代理（sim 核心審查）
- 症狀：verification.md 的 L1 表列出 `TestRTPExhaustive`、`TestRTPConvergence`、`FuzzDecodeClientMessage`，`combat.go` 的註解也引用前者，但三支都不存在；`games/memory-rush/internal/sim/combat` 沒有任何測試，命中判定只被「有命中、有擊殺」的寬鬆斷言碰到。把某種目標的擊殺門檻（Go 與 TS 一起）改掉，沒有任何測試會失敗；CI 的 fuzz 步驟也指向不存在的目標。
- 根因：對照表先於實作寫好，之後沒有任何機制回頭核對「表上的名字是否存在」；文件宣稱的防線和實際的防線走兩條路。
- 為什麼沒有更早被抓到：`check-lessons.sh` 只核對 lessons 的強制手段，沒有涵蓋 verification.md 與規格裡的測試名。
- 修正：補上三支測試，以及命中判定的規格測試（`TestSweep`、`TestCrossing`、`TestPiecesFoldAtWalls`、`TestHitPicksEarliestIntersection`、`TestHitTieGoesToSmallerTargetID`、`TestBulletsSettleInIDOrder`）；結算收成 `combat.Settle` 一處，模擬與窮舉測試共用；解碼收成 `room.decodeClient` 一處。新增 `scripts/check-doc-tests.sh`，文件提到的 Go 測試名都必須存在。
- 強制手段：`scripts/check-doc-tests.sh`（CI `l0-static`、`make check-docs`；以一個不存在的名字對照確認會失敗）。RTP 與命中測試各以突變確認：門檻 +1、比較符號、平手規則、最早交點、擊殺後不移除目標、圓周邊界、相切、段尾共九個突變全數抓到。
- 狀態：已強制（只涵蓋 Go 測試；前端測試以字串命名，不在檢查範圍）
- 相關：verification.md §L1、game-rules §7、§10

### L-012　把「收到幾次 ticker」當成「過了多少時間」，漏掉的 tick 不會補回

- 日期：2026-12-05　發現於：L5 壓測結果對照
- 症狀：L5 每個 tick 只花 0.2 ms，tick 延遲 p99 卻是 158–728 ms。房間的 actor 只要卡過一次（GC、CPU 被搶、同機的壓測 bot），那間房之後的每個 tick 都晚同樣的量：整局在牆上時間被拉長，用戶端以 `S×50+e` 估的伺服器時鐘被迫跳動。
- 根因：房間每收到一次 ticker 就跑一個 tick。Go 的 ticker 在接收端忙時會丟掉沒被讀走的那幾格，於是「跑了幾個 tick」和「過了多少牆上時間」變成兩套各自計數、沒有任何地方對回來。延遲指標以 `t0 + tick × 50 ms` 為排程，量到的是累積落後，不是規格說的抖動。凡是用計時器驅動固定步長的迴圈，都要從牆上時間算「該跑到第幾步」，不能數喚醒次數。
- 為什麼沒有更早被抓到：L3 全在 synctest 的假時鐘裡跑，時間只在所有 goroutine 都阻塞時前進，ticker 永遠不會丟格；壓測的延遲數字沒有和 tick 耗時對照過。
- 修正：每次喚醒依牆上時間補跑到期的 tick（一次最多 10 個）；用醒來的實際時刻；延遲指標每跑一個 tick 記一筆。
- 第一版修正仍留著兩條時間（同日獨立審查發現）：喚醒來自固定節拍的 ticker，排程起點卻是「開局那次醒來的時刻」。開局那次晚了 25–50 ms 時，之後每個 tick 都要等下一個節拍才到期，整局固定晚一截，延遲指標被墊高最多約 25 ms；當時用「半個 tick 內也算到期」的容許量遮掩，晚 25 ms 附近反而變成 1、0、2 個交替。WAITING 與 COUNTDOWN 也還在數喚醒次數。終局：房間只有一條時間軸——WAITING、COUNTDOWN 的截止時刻與 `t0 + n × 50 ms`——下一次喚醒由它算出（`nextWake`），用單次計時器設在那個時刻；計時器不會早醒，容許量一併拿掉。通則補一句：排程與喚醒必須出自同一條時間，不能各有起點。
- 強制手段：`games/memory-rush/internal/room/catchup_test.go:TestRoomCatchesUpMissedTicks`（實作前失敗：卡住後 400 ms 醒來只到 tick 3；拿掉一次 10 個的上限以突變確認會失敗）；`games/memory-rush/internal/room/timeline_test.go:TestRoomTicksStayOnScheduleAfterLateStart`（開局晚 30 ms，之後 20 個 tick 延遲都要是 0；ticker 版本只跑到 tick 19、延遲總和 0.38 秒）；`games/memory-rush/internal/room/timeline_test.go:TestRoomPhaseDeadlinesFollowWallClock`（倒數與等真人期間卡住，仍在 3 秒、5 秒整結束；ticker 版本 3 秒時還沒開局、7.95 秒才關房）。
- 狀態：已強制
- 相關：netcode §2、backend.md §7 指標表

### L-013　模組路徑沒有網域，lint 模式的 gofumpt 把本模組當成標準函式庫

- 日期：2026-12-05　發現於：Stop hook 的 `make verify-fast`
- 症狀：`golangci-lint run` 對 41 個檔案報「File is not properly formatted (gofumpt)」，指在匯入區；`golangci-lint fmt --diff` 卻說沒有差異，`--fix` 之後檔案也不變。CI 的 L0 會因此紅。
- 根因：gofumpt 判斷標準函式庫的方法是「第一段路徑沒有點」，本專案的模組路徑 `memoryrush` 剛好也沒有點；`fmt` 指令會告訴它模組路徑，`run` 不會。於是 lint 模式的 gofumpt 要把 `memoryrush/…` 併進 std 那一組，gci 的 `localmodule` 分組又把它排回去：兩個格式器各自檢查時互相打架，依序套用時又互相抵銷，所以只有 `run` 看得到。
- 為什麼沒有更早被抓到：三角表檔還沒產生，任何一個套件型別檢查失敗時 golangci-lint 只回報那一筆，其他問題全被蓋掉；落庫套件不依賴三角表，單獨跑才現形。
- 修正：`.golangci.yml` 的 gofumpt 指定 `module-path: memoryrush`（`golangci-lint config verify` 通過；副本裡單獨跑落庫套件由 4 筆變 0 筆）。2026-12-07 模組改名為 `github.com/MiskaWu/realtime-arcade`（有網域，原本的根因不再成立），`module-path` 跟著改成新名字繼續明寫。
- 強制手段：`.golangci.yml`（`make lint-go`、CI `l0-static` 的 golangci-lint 本身）。
- 狀態：已強制
- 相關：static-analysis.md §2

### L-014　把「已知原因的失敗」當成「其餘都過」，lint 問題累積了 78 個

- 日期：2026-12-05　發現於：在放入三角表的副本裡跑完整 golangci-lint
- 症狀：三角表檔受保護、要由使用者產生；在那之前每次 golangci-lint 都只報一筆 typecheck（檔案不存在），代理當成已知原因略過。整個開發期間其他 lint 結果全被蓋住，在副本裡補上三角表後一次跑出 78 個問題（多餘的抑制註解 32、日誌寫法 15、未檢查的關閉錯誤 5、變數遮蔽 5 等）；CI 的 L0 會紅。
- 根因：golangci-lint 只要有套件型別檢查失敗，就只回報那一筆、其他規則的結果不出現；「這次失敗的原因我知道」被讀成「這個檢查其他部分沒問題」。凡是一個檢查會因單一原因整體失效的，已知原因的失敗等於沒有跑。
- 為什麼沒有更早被抓到：替代設定（overlay）讓 `go build`、`go test` 都能跑，只有 golangci-lint 與 govulncheck 不吃它，而它們失敗的訊息每次都一樣，看起來像是「同一個已知問題」。
- 修正：78 個全部修掉（沒有行為錯誤；靜態檔改以網站根目錄為界讀取；這一步只擋了「..」、沒擋符號連結，見 L-017）；副本裡完整 golangci-lint 0 筆、govulncheck 無漏洞。
- 強制手段：寫進 AGENTS.md「容易踩的地方」。產生檔就位後 CI 的 golangci-lint 本身會擋，但「已知原因的失敗遮住其他結果」這件事無法一般化地自動偵測。
- 狀態：僅慣例
- 相關：L-013、static-analysis.md §2

### L-015　壓測端把伺服器的暫時錯誤當成永久失敗，開發機磁碟一卡就量不到容量

- 日期：2026-12-05　發現於：L5 壓測（每階 100 房）
- 症狀：第二階開始的同一刻，資料庫剛好做定期檢查點，這台 WSL 虛擬磁碟同步一次卡了 2.8 秒；建立玩家的等待上限是 2 秒，同一刻湧入的 400 次訪客登入全部回 500。壓測端把每一次都記成錯誤、bot 直接放棄，壓測在 100 房就以「errors」停下，tick 耗時其實只有 0.2 ms。
- 根因：壓測端的「錯誤」混了兩種東西：協定本來就允許重試的暫時錯誤，和重試也救不回來的失敗。L-006 為了不讓失敗被藏起來，把所有登入失敗都算進停止條件，卻沒有照協定（protocol.md §6）區分哪些失敗該重試。
- 為什麼沒有更早被抓到：之前每階只加 25 房，100 次登入在檢查點之外就做完了；登入失敗的測試只用限流（429）情境。
- 修正：登入照 protocol.md §6 重試，每階記 `login_retries`：500 只重試一次；503 照 Retry-After 等完再試，最多 4 次；429 刻意不重試、算錯誤（壓測設定錯了才會碰到）。第一版寫成「5xx 一律退避重試 4 次」、註解說「像真人用戶端一樣」，同日審查指出前端的登入根本不重試、協定也不是這樣寫；重試規則要從協定推，不從「感覺合理」推。README 指標表的房數一列同時列出登入重試次數，靠重試才合格的一階看得出來。
- 強制手段：`games/memory-rush/internal/loadtest/run_test.go:TestLoginRetriesServerErrors`（實作前失敗：500 時只請求 1 次、沒有重試；照協定改寫後，舊版在「兩次 500」與「照 Retry-After 等」兩格失敗）；L-006 的 `TestRunCountsLoginFailures` 照舊通過，限流仍算錯誤。
- 狀態：已強制
- 相關：verification.md §L5、L-006

### L-016　協程有一條退出路徑沒回報原因，等它的一方永遠等下去

- 日期：2026-12-05　發現於：L5 壓測（時間到之後程式不結束）
- 症狀：壓測時間到、伺服器已經閒置 8 分鐘，壓測程式還在等 70 個 bot 結束，結果檔沒寫出來，12 分鐘的量測整個遺失。協程堆疊顯示它們都卡在 `PlayOn` 等「讀取結束的原因」。
- 根因：bot 的讀取協程有兩條退出路徑：讀取失敗時先回報原因再退出；被取消時若正卡在「把訊息交給主迴圈」，就直接退出、不回報。主迴圈看到佇列關了就去讀原因，於是永遠等。凡是「關閉通道 + 另一個通道送原因」的寫法，原因的回報都要放在唯一的退出點（defer），不能散在各條路徑上。
- 為什麼沒有更早被抓到：卡住要同時滿足「主迴圈正在處理訊息、佇列已滿 64 則、此刻被取消」；之前的壓測每階 25 房，時間到時很少有 bot 剛好落在這個窗口，或卡住了但數量少、沒人發現程式結束得慢。
- 修正：讀取協程改成單一退出點，在 defer 裡先回報原因、再關佇列；被取消時回報 `ctx.Err()`。
- 強制手段：`games/memory-rush/internal/botclient/botclient_test.go:TestPlayOnReturnsWhenCanceledMidDelivery`（實作前失敗：取消後 5 秒沒回來）。
- 狀態：已強制
- 相關：L-007、`games/memory-rush/internal/botclient/botclient.go` `PlayOn`

### L-017　註解宣稱「結構上做不到」，實際只擋了一半，也沒有測試釘住

- 日期：2026-12-05　發現於：獨立審查（lint 修正之後的那一輪）
- 症狀：靜態檔服務的註解寫「一律經 dir 為根的 fs.FS 讀檔，結構上讀不到 dir 以外」。審查在 dist 放一個指向外部檔案的符號連結，`GET /leak.txt` 回 200 和外部內容；指向外部目錄的連結也一樣。另外 `GET /v1%2fnope` 會退回首頁，和「/v1/ 不會退回首頁」的註解不符。
- 根因：`os.DirFS` 只讓名稱含「..」的路徑無效，不管符號連結；ServeMux 依原始路徑比對，編碼過的斜線讓 `/v1%2f…` 不進 `/v1/` 的路由。兩處都是把「我以為的性質」寫進註解，卻沒有一條測試去試著打破它。凡是宣稱「結構上不可能」的安全性質，都要有一條測試從攻擊者的角度試一次。
- 為什麼沒有更早被抓到：`TestStaticAndUnknownPaths` 只試了 `..` 與一般路徑，沒有符號連結、沒有編碼過的斜線；lint（gosec）的提示被當成「改用 fs.FS 就好」處理掉。
- 修正：啟動時以 `os.OpenRoot` 開前端目錄（開不了就啟動失敗），HTTP 層只拿到這個受限的 `fs.FS`；退回首頁前用解碼後的路徑再擋一次 `/v1/`。
- 強制手段：`games/memory-rush/internal/api/api_test.go:TestStaticAndUnknownPaths`（實作前失敗：兩個符號連結回 200 和外部內容、編碼過斜線的 v1 路徑回首頁）；`games/memory-rush/internal/app/webdir_integration_test.go:TestServedWebDirBlocksSymlinkEscape`（經正式組裝流程打符號連結；第二輪審查發現原本只有 api 套件自己開目錄的測試，把 New 改回 os.DirFS 所有測試照過，補上後以同一個突變確認會失敗）；`games/memory-rush/internal/app/webdir_integration_test.go:TestNewFailsWhenWebDirMissing`（以突變確認：不檢查目錄時會失敗）。
- 狀態：已強制
- 相關：backend.md §7、`games/memory-rush/internal/api/http.go` `staticHandler`

### L-600　統計值只寫「可加」，沒分跨時間與跨分組，也沒定每筆資料歸哪個桶

- 日期：2026-12-08　發現於：獨立審查（arcadeops 介面合入前）
- 症狀：介面草稿把重複結算、局數、在線取樣次數都標成「可加」。照字面實作：同一個結算鍵的兩筆分屬兩個分鐘桶或兩個部署版本時，每一列各算到 1 筆，重複結算回 0；同一局有真人與 bot 時局數跨列相加會重複；在線取樣次數跨列相加會把平均算成一半。帳本分錄、退款、百家樂同一手的押注各取不同時刻歸桶，相鄰兩桶會各差一次。
- 根因：一個統計值有兩種合併方向（跨時間桶、跨維度列），性質可以不同；「依鍵分組再計數」的檢查只在分組範圍內有效，必須先對全部資料配對、再把結果歸到單筆紀錄的桶與維度。凡是後台或演練要合併的統計值，都要同時寫兩種合併規則與每筆資料的歸屬時刻。
- 為什麼沒有更早被抓到：草稿沒有程式與測試，規格只列了單一桶、單一分組的契約測試例子，沒有「分鐘桶相加等於整段」這種跨分組的斷言。
- 修正：`platform/opsmetrics/SPEC.md` §4 的歸屬時刻表、§6 的合併規則表、§6.2 的重複結算算法；在線取樣次數移到每個桶一筆的 `BucketInfo`（屬於桶、不屬於列，全零列不回也不影響平均）；§9 的契約測試加上跨桶、跨版本、一局多人、跨分鐘的結算事件。
- 強制手段：目前只有規格裡的契約測試清單（`platform/opsmetrics/SPEC.md` §9）；測試程式隨 `platform/opsmetrics` 的 Go 程式（ADR-0003 合併後）一起寫，寫好後改成「已強制」並指向測試名。
- 狀態：部分強制
- 相關：ADR-0002、裁決 D-02

### L-601　公開寫入面的上限綁在免費可領的身分上，檢查順序讓加總先於逐格

- 日期：2026-12-08　發現於：資安審查（arcadeops 介面合入前）
- 症狀：用戶端回報的限流以連線憑證為鍵，而訪客憑證可以無限領，一個來源領 50 張就有 50 倍的配額；去重的 id 沒有上限，儲存跟著回報量長。直方圖只檢查「總次數等於成功重連數」，送一格 2^64−1 再配一格 1，`uint64` 加總繞回後檢查通過。
- 根因：上限要綁在取得成本高的東西上（有進行中工作階段的玩家、執行個體總量），不能只綁在免費發放的憑證上；加總類的檢查要先保證每一項都在範圍內，否則溢位會讓「總和相等」變成假證據。
- 為什麼沒有更早被抓到：規格只寫了「每個 token 多少份」與「總數相等」，沒有人把「領很多張 token」與「單格極大值」當成情境。
- 修正：`platform/opsmetrics/SPEC.md` §5：只收有進行中（或剛結束 5 分鐘內）工作階段的玩家；限流以玩家為鍵，另加每 IP 與每個執行個體的總量；去重每位玩家只記 8 個 id、跟工作階段過期；直方圖逐格檢查上限再加總並偵測溢位。§9 加上 50 張訪客憑證與 2^64−1 的契約測試。
- 強制手段：規格的契約測試清單；測試程式隨 `platform/opsmetrics` 的 Go 程式一起寫。
- 狀態：部分強制
- 相關：裁決 D-01、ADR-0002 決策 6

### L-602　回應裡沒有玩家識別碼，就當成已經去識別

- 日期：2026-12-08　發現於：資安審查與三輪流程審查（arcadeops 介面合入前）
- 症狀：每修一次，就找到一條新的路從公開頁面看出單一真人：
  - 一格只有一個人。
  - 真人與 bot 混在同一列，減掉 bot 列。
  - 同一天前後兩次相減，或兩個檢視之間相減。
  - 補位 bot 的數量由真人人數決定（1 位真人加 3 個補位 bot 就露出來）。
  - 用免費訪客帳號把一格湊滿門檻，扣掉自己的注。
- 根因：去識別不是看「有沒有識別碼欄位」。在能自己開帳號、也知道補位規則的對手面前，門檻式隱藏守不住；每補一條規則，只是把洞換一個地方。
- 為什麼沒有更早被抓到：ADR 與規格只檢查欄位清單（沒有 ID、IP、顯示名稱），之後每輪只針對上一輪的例子補規則，沒有先問「門檻式隱藏擋得住哪一種對手」。
- 修正：v1 公開頁面不放任何真人資料，也不放和真人同房的 bot；只放演練的 bot，逐款開放、預設關閉，開關記錄開放時刻、只公開開放後才開始的演練（`platform/opsmetrics/SPEC.md` §11、ADR-0002 決策 8）。為了公開真人資料加的規則（日桶、只放已完成的日子、單一固定形狀、人數門檻、互補隱藏、凍結）全部刪除。要公開真人統計，需要另一份設計（例如加噪）並經擁有者同意。
- 強制手段：§11 的 L3 斷言：經公開入口的任何請求，回應裡沒有 `player_kind = HUMAN` 的列，也沒有和真人同房的 bot 的列；另用「1 位真人加 3 個補位 bot」與「1 位真人加 1 個演練 bot、該款未開放」的資料各造一次。演練列逐款開放、預設關閉，開放條件是該款通過 §9「演練與真人不同房」的契約測試，而且這條測試持續作為該款 CI 的必要檢查，之後改配對或設定時仍會擋；另有 L3 斷言：開放前與真人同房的演練，打開開關後也不會上公開頁。斷言隨後台程式一起寫。
- 狀態：部分強制
- 相關：ADR-0002、驗收 F4

<!-- 新條目加在這裡，編號遞增，不重用 -->
