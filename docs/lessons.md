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

**commit 規則**：`fix:` 開頭的 commit 必須有一行 `Lesson: L-xxx`，或 `Lesson: none（理由）`，例如「拼字錯誤」。由 lefthook `commit-msg` 與 CI 檢查。任何 commit 的 `Lesson:` 行裡寫到的每一個編號，都要是本檔裡存在的條目（行首的 `### L-xxx`，範本 L-000 不算）；CI 的 `scripts/check-commit-msgs.sh` 看合併後的樹檢查。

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
- 再犯：2026-12-08　發現於：獨立審查（PR #60 第一、二輪）。部署說明宣稱站台設定的 WebSocket 那段健康看 healthz、每段覆寫 X-Real-IP「由 check.sh 強制」，check.sh 實際只查整份檔至少有一個 X-Real-IP、沒查健康檢查路徑，也沒有測試試過排空中的位子；第二輪又發現說明寫的 edge-caddy 全域 trusted_proxies 前提方向相反（只信任前一跳、沒開 trusted_proxies_strict 時，Caddy 取 X-Forwarded-For 最左、用戶端填得進去的值），同樣沒有測試試過。同一類：把以為的性質寫進說明，沒有一條測試從反方向試著打破它。修正在 PR #60：check.sh 逐段檢查，site.test.sh 實跑 Caddy 驗排空、兩段的 X-Real-IP 與 trusted_proxies 的三種設法，說明照實測改寫。
- 強制手段：`games/memory-rush/internal/api/api_test.go:TestStaticAndUnknownPaths`（實作前失敗：兩個符號連結回 200 和外部內容、編碼過斜線的 v1 路徑回首頁）；`games/memory-rush/internal/app/webdir_integration_test.go:TestServedWebDirBlocksSymlinkEscape`（經正式組裝流程打符號連結；第二輪審查發現原本只有 api 套件自己開目錄的測試，把 New 改回 os.DirFS 所有測試照過，補上後以同一個突變確認會失敗）；`games/memory-rush/internal/app/webdir_integration_test.go:TestNewFailsWhenWebDirMissing`（以突變確認：不檢查目錄時會失敗）。部署包（再犯後補）：`deploy/bundle/check.sh`（每個 reverse_proxy 含一行寫法逐段檢查：WebSocket 那段健康看 healthz、其餘那段看 readyz、恰好一行 header_up X-Real-IP 且值是 client_ip）；`deploy/bundle/check.test.sh`（兩段健康檢查各改壞一次、WebSocket 那段沒帶、一行寫法沒帶、值不是 client_ip、附加寫法；實作前前四種沒被擋下）；`deploy/bundle/site.test.sh`（實跑 Caddy：排空中的位子仍收 WebSocket、其餘請求改到另一個位子，兩段的 X-Real-IP，trusted_proxies 不設、只信任前一跳、加 strict 三種；把任一段的健康檢查互換或拿掉 X-Real-IP，以突變確認會紅）。這兩支測試由 `.github/workflows/image.yml` 的 bundle job 執行，check.sh 也在 build.sh 產生部署包時先跑。
- 狀態：已強制
- 相關：backend.md §7、`games/memory-rush/internal/api/http.go` `staticHandler`

### L-018　腳本以為 HEAD 就是 PR 頭，CI 卻在 GitHub 合成的合併節點上跑

- 日期：2026-12-08　發現於：審查代理（PR #2 的流程審查）
- 症狀：第一個走 CI 的 PR（#2）`l0-static` 紅：「提交訊息不符 Conventional Commits：Merge d6be6b5… into ba7a212…」。PR 唯一的 commit 格式正確；本機在分支上跑同一支腳本是綠的。下一步的文件檢查（`scripts/check-lessons.sh` 等）因此被略過。
- 根因：`pull_request` 事件的 checkout 是 GitHub 合成的合併參照，HEAD 是「把 PR 頭合入基準」的合併節點；`check-commit-msgs.sh` 用 `rev-list base..HEAD`，假設 HEAD 就是 PR 頭，於是把不屬於 PR 的節點也算進去。腳本與 CI 對「PR 的 commit 是哪些」各有一套理解；凡是在 CI 上數 PR commit 的腳本都會踩到。
- 為什麼沒有更早被抓到：腳本只在本機分支上跑過（那裡 HEAD 就是 PR 頭）；PR #2 之前 CI 沒跑過任何 PR；腳本本身沒有測試。
- 修正：PR #6。`rev-list --no-merges`。它只略過合併節點本身，PR 的每一顆非合併 commit 照樣檢查，包括 PR 中途按「Update branch」留下的合併節點之前的 commit，以及合併進 PR 的側枝；這個性質由測試釘住，不靠「PR 不會有合併節點」的假設（main 的線性歷史管不到 PR 分支）。同時補上舊缺口：基準讀不到或數到 0 顆時改為失敗，原本回「0 個 commit 通過」。CI 的各項檢查拆成各自一步，前一項紅了後面照跑。
- 強制手段：`scripts/check-commit-msgs.test.sh`（六個情況，含基準讀不到與範圍裡沒有 commit；實作前失敗：合併節點被當成要檢查的 commit；把腳本改成只看最新一顆，或拿掉 `--no-merges`，測試都會紅），由 `scripts/run-script-tests.sh` 執行（`Makefile` 的 test-scripts 目標：verify-l0 與 `.github/workflows/ci.yml` 的 l0-static 都會跑）。
- 狀態：已強制
- 相關：L-014（一個檢查失敗，同一步其餘結果也看不到）

### L-019　產證據的腳本與查證據的腳本對標題層級各有假設，照規定貼上就必紅

- 日期：2026-12-08　發現於：審查代理（PR #3、#4 的合併後補審）
- 症狀：PR #3、#4 的 `l0-static` 紅：「PR 本文缺少「## 證據」段落或其中沒有 … 表格」。兩個 PR 都照交接文件把 `verify-report.sh` 的輸出原樣貼在「## 證據」底下，表格明明在。同一步後面的提交訊息檢查因此沒跑到。
- 根因：`verify-report.sh` 的第一行是 `## 驗證結果：…`（`docs/verification.md` 也這樣規定），`check-pr-evidence.sh` 則把證據段落切在下一個 `## `。兩支腳本各自照自己的規格寫，沒有任何一處把「報表貼進 PR 範本」這條路接起來跑過；交接文件又要求原樣貼上，所以照規定做的 PR 必紅。檢查腳本也把程式碼區塊裡貼上的 `## ` 當成標題。
- 為什麼沒有更早被抓到：兩支腳本都沒有測試；PR #3、#4 在 ruleset 生效前、CI 還沒跑完就合併，紅燈沒人看。
- 修正：PR #6。報表標題降成三級（失敗輸出降成四級），規格一起改；檢查腳本略過程式碼區塊裡的行。腳本測試改由執行器依檔名自動收集（`scripts/*.test.sh`），不再靠人在 CI 那一行接名字。
- 強制手段：`scripts/check-pr-evidence.test.sh`（用真的 `scripts/verify-report.sh` 加假的 make 產生報表，照原樣貼進 PR 範本再檢查；實作前失敗：四個該過的情況全被擋下；只還原檢查腳本時，程式碼區塊那個情況會紅；「## 證據」只出現在程式碼區塊裡時要擋下），由 `scripts/run-script-tests.sh` 執行（`Makefile` 的 test-scripts 目標：verify-l0 與 `.github/workflows/ci.yml` 的 l0-static 都會跑）。
- 狀態：已強制
- 相關：L-018（同一類：腳本與 CI 對同一份輸入各有理解）

### L-020　腳本測試在 git hook 裡跑，暫存 repo 的操作會做到真的 repo 上

- 日期：2026-12-08　發現於：審查代理（PR #6 的流程審查）
- 症狀：審查代理在暫存 repo 重現：從 worktree 的 pre-push hook 執行 `scripts/check-commit-msgs.test.sh`，真的 repo 被重新 init、worktree 的分支多了一顆「chore: 基準」、共用 repo 多了 `pr` 分支、worktree 停在合成的合併節點上，測試照樣回報通過。這台機器沒裝 pre-push hook，實際沒有發生。
- 根因：git 執行 hook 時會匯出 `GIT_DIR` 等變數，優先於 `git -C <目錄>`；測試假設 `-C` 就能把操作關在暫存目錄。`lefthook.yml` 的 pre-push 跑 `make verify-l0`，腳本測試一接進 L0，每次推送都會在 hook 環境裡跑。凡是在暫存 repo 裡操作 git 的測試都有同一道縫。
- 為什麼沒有更早被抓到：測試只在一般 shell 與 CI 跑過，兩處都沒有 `GIT_DIR`。
- 修正：PR #6。每支腳本測試開頭清掉 `git rev-parse --local-env-vars` 列出的變數，建暫存 repo 之前確認那個目錄不在任何 repo 裡，建好後確認 git 目錄真的在暫存目錄裡；也不讀使用者與系統的 git 設定。腳本測試改由執行器跑：每支都在誘餌 repo 裡跑，工作目錄、`GIT_DIR`、`GIT_WORK_TREE` 都指向誘餌，測試不論沿用變數、還是清了變數卻忘了 `-C` 直接寫所在目錄，寫到的都是誘餌；跑完誘餌的分支、HEAD、reflog、設定檔與工作樹必須不變，一支失敗不中斷，全部跑完才判定。之後新增的測試自動受這道檢查。第二輪審查發現第一版執行器在 repo 根目錄跑測試，「忘了 `-C`」那一型會直接寫進真的 repo、執行器看不到，因此改成工作目錄也是誘餌。第三輪審查發現執行器自己的測試裡「沿用 `GIT_DIR`」那個情況沒用 `-C`，拿掉執行器的 `GIT_DIR` 也照樣被抓到；改成 L-020 原本的形狀（沒清變數、用 `-C` 寫自己的暫存 repo），並讓執行器也比對設定檔與工作樹。第四輪審查發現執行器自身沒被釘住：它自己清變數的那一行、比對 HEAD 與 reflog 的幾行，拿掉都沒有測試會紅；執行器的測試又只經由執行器跑，執行器把失敗吞掉時，這支的紅燈也一起被吞。補了在 hook 環境裡跑執行器的哨兵情況、只多寫一筆 reflog 與只切成分離 HEAD 的情況，`make test-scripts` 改成先在執行器外直接跑執行器的測試。第五輪審查的建議也收了：兩支都跑完才判定，「不讀使用者的全域 git 設定」補上測試。
- 強制手段：`scripts/run-script-tests.sh`（實作前失敗：沒清變數的 `scripts/check-commit-msgs.test.sh` 改掉了誘餌，執行器報「不封閉」）；`scripts/run-script-tests.test.sh`（執行器自己的測試：沿用 `GIT_DIR`（L-020 原本的形狀）、忘了 `-C`、只改設定檔、只在所在目錄留下檔案、只多寫一筆 reflog、只切成分離 HEAD，六型都要報「不封閉」；在 hook 環境（工作目錄與 `GIT_DIR` 都指向哨兵 repo）跑執行器，哨兵不變；一支失敗後面照跑、沒有測試要失敗；每個情況把執行器複製到暫存目錄再跑，執行器壞掉也不會遞迴跑到真的測試。實作前失敗：在第一版執行器上 9 項斷言有 5 項紅；突變確認：執行器不設 `GIT_DIR`、工作目錄改回 repo 根目錄、第一支失敗就停、拿掉 nullglob、只比對分支、拿掉執行器自己清變數那一行、不比對 reflog、不比對 HEAD 與 reflog，各自會紅），由 `Makefile` 的 test-scripts 目標先直接執行一次、再經由執行器執行，兩支都跑完才判定（verify-l0 與 `.github/workflows/ci.yml` 的 l0-static 都會跑；突變確認：執行器不看結束碼、或失敗也回 0 時，`make test-scripts` 的結束碼不是 0，改前是 0；執行器的測試紅了，其他腳本測試照樣跑完，改前整批沒跑）。使用者的全域 git 設定不影響執行器：全域設定指向一定失敗的 hook 時照常通過（突變確認：拿掉執行器蓋掉 `GIT_CONFIG_GLOBAL` 的那一行會紅）。
- 狀態：已強制
- 相關：L-018、L-019（同一批腳本測試）

### L-021　本機的 workflow 檢查比 CI 寬：外部工具不在 PATH 上時安靜略過

- 日期：2026-12-08　發現於：G0 PR 的 CI（l0-static 的 `make lint-ci`）
- 症狀：審查 workflow 的 plan 步驟在同一個指令裡讀寫 `$GITHUB_OUTPUT`，CI 的 actionlint 回報 shellcheck SC2094 而失敗；同一份檔在本機跑 `make lint-ci` 通過，結束碼 0。
- 根因：actionlint 只在 PATH 上找得到 shellcheck 時才檢查 `run:` 的腳本，找不到就不做也不提示。CI 的執行環境預裝 shellcheck，本機沒有，所以同一個目標在兩處檢查的範圍不同，版本也沒釘。凡是「依 PATH 決定要不要做」的檢查，都要把工具釘版並明確指定，不讓環境決定範圍。
- 為什麼沒有更早被抓到：`make lint-ci` 在本機一直是綠的，沒有任何輸出提到 shellcheck 被略過；也沒有一條測試拿一個一定有 shellcheck 問題的 workflow 去餵它。
- 修正：新增 `scripts/shellcheck.sh`，用 `uv tool run` 取釘版的 `shellcheck-py`；Makefile 與 `scripts/verify-fast.sh` 的 actionlint 一律帶 `-shellcheck=scripts/shellcheck.sh`；版本登記在 references 並由 `check-versions` 比對。plan 步驟改成先寫暫存檔再讀。
- 強制手段：`scripts/shellcheck.test.sh` 的「actionlint：shellcheck 抓到同一指令讀寫同一檔（SC2094）」（以突變確認：把 `-shellcheck=` 設成空字串時這案失敗）；`scripts/check-versions.sh` 的 shellcheck 列。
- 狀態：已強制
- 相關：L-014、`.github/workflows/review.yml` plan 步驟、`Makefile` `ACTIONLINT`

### L-022　必要檢查只看名稱與結論：被略過算通過，同名的檢查別人也做得出來

- 日期：2026-12-08　發現於：G0 PR 的流程審查（code-reviewer 與 security-reviewer 各自提出）
- 症狀：審查 workflow 的 `review-passed` 依賴 plan；fork 來的 PR 或草稿讓 plan 被條件略過時，`review-passed` 也跟著略過，而規則集把略過當成通過。另外，同 repo 的 PR 可以在自己的 workflow 加一個叫 `review-passed` 的 job（或要 `checks: write` 自己寫檢查結果），必要檢查只比對名稱，分不出是誰產生的。`check-workflow-secrets.sh` 只認 `secrets.<名稱>`，`toJSON(secrets)`、`secrets[...]`、`secrets: inherit` 都繞得過。
- 根因：把「檢查跑過且綠」當成「檢查的目的達成」，沒有從攻擊者的角度問：這個綠燈還能怎麼得到。必要檢查是名稱加結論的比對，任何會影響名稱或讓 job 不執行的路徑都是缺口；擋特定寫法的掃描，也要先問「不寫成那個樣子還拿得到嗎」。
- 為什麼沒有更早被抓到：當時的腳本測試只餵「正常的審查 workflow」與「明顯違規」兩種資料，沒有「被略過」與「另一個 workflow 冒名」的資料；秘密掃描的 fixture 只有具名引用。
- 修正：`review-passed` 改成 `if: always()`，前置沒成功就失敗；用基準分支的 `scripts/check-review-check.sh` 掃 PR 的 workflow，別的 workflow 出現 `review-passed`、要 `checks`／`statuses` 寫入權、job 名稱用運算式拼字就失敗，`review.yml` 的觸發只能是 `pull_request_target`。秘密掃描在去掉註解、具名引用與 `secrets:` 對映鍵後，只要還出現 `secrets` 就失敗。第二輪審查（PR #14）再找到兩種繞法：`"review-p\x61ssed":` 這類 YAML 跳脫、兩格縮排的運算式 job 名稱都躲得過字面比對與寫死縮排的 awk；改成先用釘版的 yq（`tools/yq`，用基準分支那份）解析，比對解碼後的 job id、job 名稱、權限與觸發，原本的字面比對留作第二層，解析不了的檔不放行；找檔不分大小寫，`.YML` 也掃（第二輪審查的建議）。失敗案一律比對錯誤訊息：解析失敗會擋下所有檔，只看結束碼分不出擋的是不是要測的那條規則。
- 強制手段：`scripts/check-review-check.test.sh` 的跳脫字元、兩格縮排、行內物件觸發、大寫副檔名等案（第二輪加的七案在修前的腳本上有六案回 0；大寫副檔名案在加 nocaseglob 前回 0）與 `scripts/check-workflow-secrets.test.sh` 的「toJSON(secrets)」「secrets: inherit」「具名傳遞」三案（實作前失敗：修前的秘密掃描對 `toJSON(secrets)` 回 0；冒名的 workflow 沒有任何檢查）；`.github/workflows/review.yml` 的「PR 不得偽造 review-passed」步驟。
- 狀態：已強制（規則集要求 `review-passed` 的來源是 GitHub Actions，仍待擁有者設定，見 `docs/handoff.md`「請協調線處理」）
- 相關：憲法第 10 條、`scripts/check-review-check.sh`、`scripts/check-workflow-secrets.sh`

### L-023　workflow 沒寫 shell 時不帶 pipefail：管線後段的 tee 把審查不通過蓋成綠燈

- 日期：2026-12-08　發現於：PR #14 的審查（必須修第一項）
- 症狀：審查 workflow 的 `review-passed` 最後一步是 `scripts/review-gate.sh … | tee -a "$GITHUB_STEP_SUMMARY"`。審查不通過、逾時或沒有任何審查者時 `review-gate.sh` 回 1，但這一步照樣綠，`review-passed` 就綠，再配上自動合併，沒過審查的 PR 會被合進 main。
- 根因：GitHub 在 run 步驟沒寫 `shell` 時跑 `bash -e {0}`，不帶 `pipefail`；明確寫 `shell: bash` 才是 `bash --noprofile --norc -eo pipefail {0}`。本 repo 的腳本都自己 `set -o pipefail`，寫 workflow 時就以為步驟也是，但步驟的 shell 是平台的預設值，不是腳本的。「看不見的預設值」決定了結果，卻沒有任何一處把它寫成明文、也沒有檢查。
- 為什麼沒有更早被抓到：`review-gate.sh` 自己的測試只驗它的結束碼，沒有驗「結束碼傳到 job 的結論」這一段；actionlint 與 shellcheck 都不檢查 `shell` 有沒有寫，本機也沒辦法跑 workflow。L-022 修 `review-passed` 時補了「被略過算通過」的路，同一個 job 的最後一步卻沒有問「這一步的失敗會不會真的讓 job 紅」。
- 修正：三個 workflow 頂層都加 `defaults: run: shell: bash`；新增 `scripts/check-workflow-shell.sh`，用釘版的 yq 解析每個 workflow，頂層預設必須是 bash，job 的 `defaults` 與步驟的 `shell` 只能不寫或寫 bash，解析不了就失敗；接進 `make lint-ci`（CI 的 l0）與 `scripts/verify-fast.sh`。行為登記在 `docs/references.md` §4「GitHub Actions 的預設 shell」。
- 強制手段：`scripts/check-workflow-shell.test.sh` 的六案（實作前失敗：腳本不存在時「頂層預設 bash」案回 127；加上檢查後、補 `defaults` 之前，本 repo 三個 workflow 都被擋下）；`Makefile` `lint-ci`。
- 狀態：已強制
- 相關：L-022、L-014、`.github/workflows/review.yml` 的 `review-passed`

### L-024　本機暖快取、CI 冷快取：把 stderr 混進要解析的輸出，只在乾淨機器上壞

- 日期：2026-12-08　發現於：PR #14 頭 90a060d 的 CI（l0-static 的 `make lint-ci`）
- 症狀：`scripts/check-workflow-shell.sh` 在 CI 回報「ci.yml 無法解析成單一份 YAML 文件」，底下印的卻是正確解出來的 JSON；同一份檔在本機通過。`scripts/check-review-check.sh` 有同樣的寫法，在審查 workflow 裡會讓每個 PR 的 `review-passed` 都紅。
- 根因：兩支檢查用 `json=$(parse … 2>&1)` 收 yq 的輸出再交給 jq。乾淨機器第一次跑 `go tool` 會在 stderr 印「go: downloading …」，混進 JSON 就解不出來。本機的模組快取是暖的、從來不印，所以「stderr 是空的」這個假設只在本機成立。要解析的輸出只能拿 stdout；stderr 是給人看的，內容隨環境變。
- 為什麼沒有更早被抓到：測試直接呼叫真的 yq，而本機與測試都在暖快取上跑，stderr 永遠是空的；沒有一案讓解析器在 stderr 印東西。本機重現：把 `GOMODCACHE` 指到空目錄，修前的腳本同樣誤報。
- 修正：解析抽成 `scripts/lib/yq-json.sh` 的 `yq_json`，stdout 與 stderr 分開收，stderr 只在 yq 失敗時當成原因印出、成功時轉印到 stderr；輸出不是 JSON、多份文件、yq 失敗都不放行。`YQ` 環境變數可換成替身（只給測試用）。`make setup-ci` 先下載 `tools/yq` 的模組，CI 不在檢查途中下載（只是加速，不取代分開收）。
- 強制手段：`scripts/check-workflow-shell.test.sh` 與 `scripts/check-review-check.test.sh` 各三案「解析器在 stderr 印下載訊息，stdout 是正確的 JSON」「解析器的輸出不是 JSON」「解析器失敗」（實作前失敗：修前的腳本不看 `YQ`，後兩案回 0；改用空的模組快取跑修前的腳本會誤報）；`scripts/lib/script-test.sh` 的 `expect_out` 比對擋下的原因。
- 狀態：已強制
- 相關：L-021（本機與 CI 的檢查範圍不同）、L-022、L-023、`scripts/lib/yq-json.sh`

### L-025　depguard 的套件規則只做前綴比對，「通用化」寫成萬用字元會整批失效

- 日期：2026-12-08　發現於：F0 把 `.golangci.yml` 的 sim-pure 等規則從搶記憶體改成對 `games/*` 通用時
- 症狀：把 `games/memory-rush/internal/sim` 換成 `games/*/internal/sim` 之後，sim 底下的每個 import 都被 sim-pure 擋下（16 筆誤報）；反過來，若 deny 規則寫成萬用字元，會變成「永遠不匹配、什麼都沒擋」而沒有任何報錯。
- 根因：depguard 的 `pkg`、`allow` 是前綴比對，不是 glob（只有 `files` 是 glob）。設定檔讀得懂、`config verify` 也過，行為卻和字面不同。
- 為什麼沒有更早被抓到：之前只有一款遊戲，規則寫死路徑，沒有人需要通用化。同一次還發現一個更早就有的洞：`**/internal/sim/**/*.go` 這個 glob 至少要一層子目錄，sim 最上層的檔案（例如 `hash.go`）完全沒被 depguard 檢查，引入 `time` 也不會報；沒有任何測試故意放一個違規 import 看它擋不擋。
- 修正：規則範本放 `scripts/templates/golangci-game.yml.tmpl`，`scripts/gen-golangci.sh` 依 `games/*` 產生逐款規則；`--check` 在 L0 比對 `.golangci.yml` 與 `games/*` 是否同步（`lint-go` 依賴 `lint-games`，CI 的 l0-static 跑 `make fmt-check lint-go …`，所以 CI 也會擋漂移）。新增遊戲只要有目錄與重新產生，沒有手寫路徑。
- 強制手段：`scripts/scaffold.test.sh`（`make test-scaffold`，在暫存副本產生空遊戲，sim 最上層檔案放 `import "time"`，斷言輸出含 `(depguard)` 與 `sim-pure-<id>`；自檢：拿掉範本的最上層 glob 後同一違規不再被擋，也就是舊寫法下這條測試會紅）；`scripts/gen-golangci.sh`（`--check` 由 `make lint-games` 在 `make verify-l0` 執行，新遊戲沒重產就失敗）。
- 狀態：已強制
- 相關：`scripts/templates/golangci-game.yml.tmpl`、docs/static-analysis.md §2

### L-026　逐款的 shell 迴圈吞掉前面幾款的失敗，整層回 0

- 日期：2026-12-08　發現於：F0 PR 的流程審查（#7 第一輪）
- 症狀：把 Makefile 改成對 `games/*` 逐款執行之後，`for g in $(GAMES); do a && b; done` 這種迴圈裡，排前面的遊戲測試失敗，`make verify-l1` 照樣回 0；多一款遊戲目錄後，`lint-web`、`verify-l4` 的失敗也變成 0。改前（只有一款）同樣的失敗回 2。
- 根因：`a && b` 的前面失敗不觸發 `bash -e`，迴圈的結束碼只取最後一個指令。「這款遊戲有沒有前端、Python、sim、Playwright」的判斷又散在十一個迴圈與 `verify-fast.sh` 裡，每處各自寫一份條件，沒有一個宣告的地方。
- 為什麼沒有更早被抓到：只有一款遊戲時，迴圈只跑一次，結束碼就是那一款的；沒有任何測試用兩款遊戲、讓排前面的那款失敗。
- 修正：每款遊戲在 `games/<id>/game.mk` 宣告能力（`CAPS_<id>`），Makefile 推導各層的遊戲清單，每層做成 pattern 目標（`l1-sim-%` 等），一個指令一行，失敗由 make 停下。
- 強制手段：`scripts/makefile-layers.test.sh`（暫存目錄裡兩款假遊戲、假的 go／pnpm，只讓排前面那款的指定指令失敗，逐行斷言每款每個指令都出現、失敗後同款後面的指令與下一款都不跑；突變確認：第一行加 `|| true`、或改回 shell 迴圈，都紅在「失敗被吞掉」那條斷言），由 `make test-scripts` 執行。
- 狀態：已強制
- 相關：L-014（一個檢查失敗，同一步其餘結果也看不到）

### L-027　產生碼漂移檢查用 git diff，忘了加入的新產生檔看不到

- 日期：2026-12-08　發現於：F0 修 `gen-check` 時，協調線指出 D 線新增協定後，產生的新檔是未追蹤的
- 症狀：`make gen-check` 在重新產生之後只看已追蹤檔的差異；產生碼出現新檔（新協定、新遊戲）卻沒 `git add` 時，檢查回 0，漂移被安靜放行。
- 根因：`git diff --exit-code` 看不到未追蹤檔。換成 `git status --porcelain` 還不夠：路徑寫成 `games/*/internal/gen/`（含萬用字元又以斜線結尾）時，`git status` 照樣不列出未追蹤檔；使用者設了 `status.showUntrackedFiles=no` 也一樣。
- 為什麼沒有更早被抓到：只有一款遊戲時，產生碼的新檔都出現在已追蹤的目錄，沒有人試過「新檔、新目錄」；沒有測試故意放一個未追蹤的產生檔看檢查會不會紅。
- 修正：`scripts/check-gen-clean.sh` 用 `git status --porcelain --untracked-files=all`，路徑一律寫成 `:(glob)…/**`。
- 強制手段：`scripts/check-gen-clean.test.sh`（暫存 repo 裡逐一在四個產生碼目錄放未追蹤新檔，斷言檢查失敗；先斷言 `git diff` 看不到它；另測 `showUntrackedFiles=no`；改回舊寫法或拿掉 `--untracked-files=all` 都會紅）；`scripts/check-gen-clean.sh`（由 `make gen-check` 執行）。
- 狀態：已強制
- 相關：Makefile 的 `gen-check`

### L-028　本機 L0 與 CI l0 的指令清單分岔，產生設定搬家漏了受管模式只有 CI 抓得到

- 日期：2026-12-08　發現於：#23 的 CI（l0-static 兩步紅），F0 與協調線先前都回報過「L0 全綠」
- 症狀：把 TypeScript 與 Python 的產生搬到 `games/memory-rush/buf.gen.yaml` 時，沒有帶上根目錄 `buf.gen.yaml` 的 `managed: enabled: true`（含 `go_package_prefix` 的 override）。少了受管模式，描述子裡的 `java_package`、`objc_class_prefix`、`csharp_namespace` 等選項不見了，八個產生檔（TS 四、Python 四）和提交的不同；本機 `make verify-l0` 沒報錯。第二個症狀同一類：`scaffold.test.sh` 在 CI 紅、本機綠，因為 CI 設了 `CI=true`，規章檢查在 CI 下找不到 `origin/main` 基準就判失敗，而測試的暫存副本不是 git repo、本機沒設 CI。
- 根因：兩份清單各自維護。`make verify-l0` 沒有 `gen-check` 與 `staticcheck`，CI 的 l0-static 有；`ci.yml` 開頭卻寫「本機與 CI 跑的是同一條指令」。「本機 L0 跑過」於是不等於「CI l0 會過」，而搬家這種只有產生碼會變的改動，恰好只有 `gen-check` 看得到。
- 為什麼沒有更早被抓到：沒有東西比對兩份清單；測試也沒有固定用 CI 的環境條件跑；回報「L0 全綠」時也沒有人對照 CI 的指令。
- 修正：`verify-l0` 補上 `staticcheck`、`gen-check`；遊戲的 `buf.gen.yaml` 帶同一段 `managed`；`scaffold.test.sh` 的副本建成有 `origin/main` 的 git repo，並固定 `export CI=true`，失敗時印出各步的實際輸出。
- 強制手段：`scripts/ci-parity.test.sh`（讀 `.github/workflows/ci.yml` 的 l0-static，每個 `make <目標>` 都要出現在 `verify-l0`；不經 make 的 run（PR 專用的三支腳本）列成已知例外清單，新增的、`run: |` 多行與沒解析到的含 make 的行都回 2 並點名；另要求每款遊戲的 `buf.gen.yaml` 的 `managed` 區塊與根目錄的相同；突變確認：拿掉 verify-l0 的 `gen-check`、`vuln`、在 ci.yml 新增目標（含有名字、run 前沒有 `- ` 的步驟）、拿掉或改動受管模式，各自轉紅）；`scripts/scaffold.test.sh` 固定 `export CI=true`、副本建 origin/main 這個參照（第二個症狀），由 `make test-scripts` 執行。
- 狀態：已強制
- 相關：L-014（一個檢查失敗，同一步其餘結果也看不到）、L-027（`gen-check` 本身的漏洞）

### L-029　golden-init 的「拒絕覆寫」只看工作樹，黃金檔被刪掉就能重錄

- 日期：2026-12-08　發現於：#23 的資安審查
- 症狀：憲法第 5 條要求重寫黃金重播要走 `make golden-update` 並先詢問擁有者；`golden-init.sh` 只看工作樹有沒有 `*.replay.pb`。黃金檔已進 git、只是在工作樹被刪掉時，放行清單裡的 `make golden-init` 照樣重錄，等於一條不經詢問的重寫路徑（審查者實測：刪掉後回 0、重產 5 個檔）。
- 根因：「已有」只用一種來源判斷。可寫的狀態（工作樹）和承諾過的狀態（git 追蹤、基準分支）是兩回事，守門要看承諾過的那份。
- 為什麼沒有更早被抓到：測試只有「沒有 cmd/replay 就失敗」，沒有任何案例是「已有黃金檔」，更沒有「已追蹤但被刪」。
- 修正：任一成立就拒絕並提示 golden-update：工作樹有、`git ls-files` 有、基準 origin/main 上有。基準 origin/main 存在卻讀不到它的樹（`ls-tree` 失敗，例如 ref 指到 blob、或 fetch 不完整）時也拒絕，訊息說「讀不到」並提示先 `git fetch origin`：讀不到不能當成「沒有」。
- 強制手段：`scripts/golden-init.test.sh`（暫存 repo＋假的 go：工作樹有、已追蹤被刪、基準上有而這條分支已刪、第一次放行並呼叫錄製；修之前第二、三案為紅；另有 gi6「origin/main 指到 blob，rev-parse 過但 ls-tree 失敗」要拒絕、訊息含「讀不到」、假的 go 沒被呼叫，並對 `||` 分支做突變，拿掉就轉紅；gi7「基準上沒有這個目錄」要放行，確認只有讀不到才拒絕），由 `make test-scripts` 執行。
- 狀態：已強制
- 相關：憲法第 5 條；`scripts/golden-init.sh`

### L-030　逐款隔離規則只寫帶斜線的前綴，遊戲根目錄的套件不再被擋

- 日期：2026-12-08　發現於：#23 的資安審查
- 症狀：範本的 `games-isolation-<id>` 寫 `…/games/<id>/`，只擋底下的套件；`games/<id>` 根目錄的套件不在 internal/ 裡、Go 也不擋，另一款遊戲 import 它時沒有任何檢查報錯（`gen/go/<協定套件>` 根套件對 platform 同理）。改前 main 的手寫規則沒有斜線，連根套件一起擋。
- 根因：為了避免 `slots` 與 `slots-x` 名字互撞而加斜線，同時失去了「剛好等於」的那一個套件。depguard 的 `pkg` 是前綴比對（L-025），沒有第三種寫法，兩種要並列。
- 為什麼沒有更早被抓到：scaffold 的測試只斷言 sim-pure 擋得下，沒有任何案例是「另一款遊戲 import 這款的根套件」。
- 修正：隔離與平台規則另加結尾 `$` 的精確比對（`…/games/<id>$`、`…/gen/go/<協定套件>$`），斜線前綴保留；重產 `.golangci.yml`。
- 強制手段：`scripts/scaffold.test.sh`（暫存副本裡讓 memory-rush 的 api 套件 import 探針遊戲的根套件，斷言輸出含 `games-isolation-scaffold-probe`；範本只有斜線前綴時為紅），由 `make test-scaffold` 與 `make test-scripts` 執行。
- 狀態：已強制
- 相關：L-025、憲法第 13 條、`scripts/templates/golangci-game.yml.tmpl`

### L-031　能力宣告沒有和目錄樹核對：漏宣告的那一層變成什麼都不跑的綠燈

- 日期：2026-12-08　發現於：#23 的架構審查（M4）
- 症狀：各層只走訪 `games/<id>/game.mk` 的 `CAPS_<id>` 宣告過的遊戲。從 `CAPS_memory-rush` 拿掉 `golden` 或 `e2e`，L2、L4 就走訪零款遊戲、什麼都不做、結束碼 0；`ci-changes.sh` 也不把 `game.mk` 或 `Makefile` 的變更算成要跑全部的層。另外 `make verify-l1 GAME=`（空值）也是走訪零款遊戲、回 0（實測確認）。
- 根因：「這款遊戲有哪些層」有兩份來源：目錄樹裡真的有什麼，和 `CAPS` 宣告了什麼，沒有任何東西核對兩者。宣告成了唯一的開關，漏寫就是安靜的略過；和 L-027、L-028 同一類：缺的檢查不會報錯，只會變成綠燈。
- 為什麼沒有更早被抓到：能力模型是這個 PR 新加的，測試只驗了「宣告了就走訪」，沒有人試過「有東西卻沒宣告」。
- 修正：新增 `scripts/check-game-caps.sh`，兩個方向都擋（有標誌檔沒宣告、宣告了沒有標誌檔、不認得的能力名、沒有 CAPS 那一行、沒有 game.mk 卻有標誌檔），掛在 `make check-governance`（CI 的 l0-static 會跑）；`GAME=` 空值在 Makefile 直接報錯；`ci-changes.sh` 把 `Makefile` 與 `games/<id>/game.mk` 的變更視為全部的層都要跑。
- 強制手段：`scripts/check-game-caps.test.sh`（十二案，每個方向各一；後來加的 server 能力兩個方向也各一案）、`scripts/makefile-layers.test.sh`（`GAME=` 空值要失敗並說明原因、不存在的遊戲要失敗、指定一款只跑那一款；舊 Makefile 下空值那案為紅）、`scripts/ci-changes.test.sh`（改 Makefile、改 game.mk 五個輸出都是 true，只改文件都不是），由 `make test-scripts` 執行。
- 狀態：已強制
- 相關：L-026、L-027、L-028

### L-032　腳手架範本與 new-game 的清單，沒有對照憲法與既有遊戲逐條核過

- 日期：2026-12-08　發現於：#23 的數學審查（M2、M3）
- 症狀：範本規格寫「規則數值只定義在這裡與 RULES.md」，但憲法第 5 條與 AGENTS.md 的來源是規格加 `sim/rules/rules.go`，RULES.md 只指向；範本 RULES.md 把憲法第 3 條要求的四種 L1 測試（帳本不變量、RTP、收斂、單次結算）併成一格；`make new-game` 登記的待補列沒有 memory-rush 已有的 `math-report`、`settle-once`，空遊戲看起來比 memory-rush 更完整。
- 根因：範本是憑印象從 memory-rush 抄出來的，沒有拿憲法條文和 memory-rush 的待補清單逐條對；範本的測試只驗「產生出來的東西能通過檢查」，不驗「內容和憲法一致」。
- 為什麼沒有更早被抓到：scaffold.test 斷言的是機制（有佔位就有待補列），沒有斷言範本的內容。
- 修正：範本規格的來源改成「這份規格與 `sim/rules/rules.go`」；RULES.md 第 3 條拆成四列、第 2 條補決定性測試一格；new-game 登記十列（加 `math-report`、`settle-once`）。
- 強制手段：`scripts/scaffold.test.sh`（斷言產生的 game-rules.md 指出來源是 sim/rules/rules.go 且不把 RULES.md 列為定義來源、RULES.md 第 3 條至少四列、待補清單有十列、只剩 math-report 與 settle-once 時規章檢查通過但放進 release/manifest.json 會被擋），由 `make test-scripts` 執行。
- 狀態：已強制
- 相關：憲法第 3、5 條；裁決 D-2026-12-08-F0-01 的「盤點補記」

### L-033　從 make 呼叫的腳本測試，會繼承 Makefile export 的 GAME

- 日期：2026-12-08　發現於：#23 第五輪架構複審（M3）
- 症狀：`make test-scripts GAME=memory-rush`（AGENTS.md 的預設寫法）時，`check-sim-tests.test.sh` 的「非預設遊戲 zed 放 float64 要被擋」失敗：外層 `GAME` 被 Makefile export 後滲進內層的純度檢查，只走訪 memory-rush，zed 的違規看不到；不帶 `GAME` 時全綠，所以本機與 CI 都沒發現。
- 根因：`Makefile` 對 `GAME` 做了 `export`，從 make 啟動的每支測試腳本都繼承它；測試裡呼叫「會讀 GAME」的腳本時沒有清掉。`makefile-layers.test.sh` 早就用 `env -u GAME` 處理，但這個寫法沒有變成每支測試共通的做法。
- 為什麼沒有更早被抓到：CI 與日常驗證都不帶 `GAME`，沒有任何一格在外層設 `GAME` 跑 `make test-scripts`。
- 修正：測試裡的 `purity()` 改成 `env -u GAME …`，要測 `GAME` 的案例自己明確帶；新增「外層 `GAME=memory-rush` 時 zed 的違規仍要被抓到」一案（舊的 `purity()` 下為紅）。
- 後續修正（F0 第二個 PR）：清 `GAME` 收進 `scripts/run-script-tests.sh` 集中做（`unset GAME`），每支測試都不會看到外層的 `GAME`；各呼叫點的 `env -u GAME` 留著當直接執行單支測試時的防線。
- 強制手段：`scripts/check-sim-tests.test.sh`；`scripts/run-script-tests.test.sh`（外層 `GAME=memory-rush` 時假測試看不到它；突變：拿掉 `unset GAME` 那行就轉紅）；驗證時 `make test-scripts` 要帶與不帶 `GAME=memory-rush` 各跑一次。
- 狀態：已強制

### L-034　規章的測試欄接受目錄，目錄一建立就算「已指向測試」

- 日期：2026-12-08　發現於：#25 的資安審查，F0 在第二個 PR 收
- 症狀：`check-game-conformance.sh` 對路徑型的參照只用 `[[ -e ]]` 判斷存在。規章寫 `games/<id>/web/e2e` 這種目錄，目錄一建立就通過，裡面有沒有測試都不看。
- 根因：「存在」被當成「有東西可驗」。目錄是容器，不是證據；指到目錄等於把檢查的責任交給之後的人。
- 為什麼沒有更早被抓到：測試只有「指向不存在的路徑要失敗」，沒有「指向存在但不是檔案的路徑」這一案。
- 修正：路徑參照只收 repo 底下的實檔：目錄、絕對路徑、含 `..`、符號連結（或解析後在 repo 外）、空檔各自失敗並說明原因。#36 的審查另指出，第一版只擋目錄，`/etc/hosts`、`../..`、指出 repo 的符號連結、空的 `.gitkeep` 都能過。
- 強制手段：`scripts/check-game-conformance.test.sh`（目錄、絕對路徑、`..`、指到 repo 外與 repo 內的符號連結、空檔各一案要失敗並說明原因；改指到目錄裡的實檔才通過）。
- 狀態：部分強制。缺口：只要是有內容（非空白）的實檔就收，沒有限定是測試或腳本檔名（例如指到 `README.md` 也過）；完整做法是只接受測試檔（`*_test.go`、`*.test.ts`、`*.spec.ts`、`test_*.py`）與 `scripts/` 的腳本，另開追蹤，見 `docs/handoff.md` 的 F0 表。
- 相關：憲法第 14 條；`scripts/check-game-conformance.sh` 第 12 項

### L-040　L4 測試隱含的時序沒寫進程式，成敗看機器快慢

- 日期：2026-12-08　發現於：L4（main 的 CI，run 47993009567、47970792030、47975288392）；本機跑 L4 時另外發現連發被本地預檢擋下
- 症狀：一、`fire-predict.spec.ts` 的最後一個斷言時好時壞：顯示籌碼 995、權威籌碼 990，去同步次數 0。二、同一支測試在本機（近乎零延遲）必紅：連發的第一發回 −1（本地預檢 `RATE_LIMITED`）。三、`four-players.spec.ts` 的四頁被分進兩個房間（三人一房、一人另一房）。
- 根因：測試裡有「這兩件事同時」「這兩件事相隔夠久」的假設，卻沒有在程式裡建立那個時序，交給排程與機器快慢決定。一、先用一次 `page.evaluate` 讀權威籌碼，再用另一次讀顯示籌碼。顯示籌碼 = 權威籌碼 − 未確認押注（netcode §6），同一瞬間不可能比權威多；多出的 5 只能是兩次讀之間瀏覽器處理了新的 Frame，把籌碼記進權威。本機照同樣的打法探測三局，有一局押 5 的第一發（朝正上方）8 秒都沒打中，在 fire_tick + 160 到期退還，籌碼正是 990→995。CI 上的兩次失敗卻不是到期退還：依 CI 紀錄，玩家連上後 3 秒倒數結束才開局，從開局到印出失敗約 7.2 秒（run 47993009567）與 7.8 秒（run 47970792030），第一發又在開局之後，到期還沒到。多出的 5 是哪一筆（例如某發命中的派彩）沒有下載 trace 確認；不管是哪一筆，兩次讀之間記進權威就會出現這個差，修法相同。每次 evaluate 是獨立的 JS 工作，中間到的 WebSocket 訊息都會被處理。`reject-rollback.spec.ts` 的「開火前籌碼 − 2」同類：被接受的那發只要在讀之前打中就會紅；`reconnect.spec.ts` 先讀序號清單、再另一次開火，為了排除新序號而加的 `filter`，在序號被重用（L-003 那一類）時正好把證據濾掉。二、連發迴圈「先開火再等 260 ms」，第一發與前一發之間只隔了等綁定的時間；CI 慢，這段超過本地開火間隔 225 ms，本機快就不到。三、`joinGame` 把載入頁面、填名、按開始綁成一步，四頁用 `Promise.all` 只保證一起開始載入，不保證一起按開始；配對從第一個人加入起只等 3 秒（`MR_MATCH_WAIT_MS`）。CI 紀錄裡三人房在第一人加入 3 秒後開房，第四人約 5 秒後才加入，自己開了一間。本機重現：讓第四頁的 JS 晚 4 秒載入，舊寫法同樣分成三人房與一人房，`joinTogether()` 四頁同房。`readme-shots.spec.ts` 同樣寫法。
- 為什麼沒有更早被抓到：一、新 Frame 落在兩次 evaluate 之間要碰巧；測試鉤子只有一個個獨立的讀取成員，沒有「一次讀齊」的寫法可循，每個測試各自拼。二、L4 只在 CI 跑，CI 的機器剛好夠慢。三、本機載入快，四頁的差距遠小於 3 秒；測試註解寫「3 秒的湊人窗內一起按開始」，程式卻沒有建立「一起按」的那個時間點。
- 修正：`games/memory-rush/web/e2e/helpers.ts` 加 `sampleAround()`（同一個 JS 工作內取樣、開火、再取樣）與 `sample()`。fire-predict 在同一份取樣裡比顯示籌碼與權威籌碼，連發改成每發之前先等；reject-rollback 等兩發都有結果才取樣，顯示籌碼比同一瞬間的權威籌碼，權威的扣款改比不受派彩影響的 `chips − paidOut`；reconnect 與開火同一瞬間讀之前的序號，拿掉 `filter`。多頁同房改用新的 `joinTogether()`：全部載入、填好名稱後才一起按開始，沒分進同一房就失敗並附各頁按下的時間；four-players、readme-shots 都改用它，單頁的 `joinGame` 留著。取樣時每個數字都先確認是有限的數，欄位改名不會讓 NaN 等於 NaN 的斷言默默通過（PR #30）。
- 強制手段：`games/memory-rush/web/eslint.config.js` 的 `no-restricted-syntax`：`e2e/**/*.spec.ts` 不得直接呼叫鉤子的 `displayChips()`、`publicState()`，要經取樣函式；不得在 `Promise.all`、`map`、`forEach` 或迴圈裡呼叫 `joinGame`（實作前失敗：main 上的 fire-predict 被擋 4 處、reject-rollback 2 處、four-players 1 處、readme-shots 1 處）。
- 狀態：部分強制，只涵蓋搶記憶體的 L4。lint 只擋兩種語法形狀：spec 裡呼叫名為 `displayChips`、`publicState` 的成員；`joinGame` 寫在 `.all`、`.map`、`.forEach` 呼叫或迴圈裡面。仍靠審查的缺口：依序 `await joinGame` 多頁；先把各頁的 `joinGame(…)` 存進變數、再 `Promise.all([a, b])`（正是原本出錯的形狀）；先包一層函式再在 `Promise.all` 裡呼叫；`Promise.race`；`Promise.allSettled` 搭配陣列字面值（裡面用 `.map` 仍會被擋）；`flatMap`、`reduce`、`Array.from(pages, fn)`；命名空間匯入（`helpers.joinGame`）與別名匯入（`import { joinGame as j }`）；用 `openGame` 加手動按開始自己拼；`h['displayChips']()`、先解構再呼叫、`.call(h)`；按下開始後登入加配對仍要在 3 秒內完成；拿兩份不同時刻的取樣比較會變的欄位、其他隨 Frame 變動的鉤子值、動作之間的間隔。一案一頁的參數化測試會被誤擋，見 `eslint.config.js` 的註解。
- 相關：netcode §6、§12；game-rules §2（MATCHING ≤ 3 秒）；L-003

### L-300　commit 前的 L0 看不到只在歷史裡掃的密鑰，推上去的分支讓每條 CI 的全歷史掃描一起變紅

- 日期：2026-12-08　發現於：推送 b/real-ip 之後補跑 `scripts/verify-report.sh L0` 做 PR 證據
- 症狀：新的 L3 測試把 L3 的假密鑰寫進環境變數表（`"MR_JWT_SECRET": "…"`），gitleaks 的 generic-api-key 抓到。commit 前照 CI l0-static 的清單逐項跑過、全綠；commit 並推送之後 `make check-secrets-history` 才紅。
- 根因：兩件事疊在一起。一、`check-secrets-history` 是 `gitleaks git --log-opts="--all"`，只掃 git 歷史；工作樹裡還沒 commit 的內容不在範圍內，所以 commit 前跑 L0 一定是綠的，而 repo 沒有掃暫存區的檢查。二、`--all` 掃所有 ref，CI 的 checkout 用 `fetch-depth: 0` 會抓下遠端每個分支，所以一個分支推上去之後，main 與其他 PR 的 l0-static 也一起掃到它；分支合不合併都一樣，只有加允許項或刪掉遠端分支解得掉，修正 commit 蓋不掉歷史。同一個值在 `harness_integration_test.go` 寫成 `[]byte("…")` 沒被抓，是因為規則要「關鍵字、等號或冒號、引號」的形狀。
- 為什麼沒有更早被抓到：commit 前的清單照 CI 抄（L-028），CI 這一項本來就只看歷史；從 commit 到推送之間沒有一關掃新 commit。
- 修正：`.gitleaks.toml` 加一條只比對這個值的允許項（逐條、附理由，照檔頭規定）。對照：同一個值放行，最後一個字改掉就照擋（`gitleaks dir` 各跑一次，結束碼 0 與 1）。
- 強制手段：沒有新增。現有的 `make check-secrets-history` 會擋，但在推送之後，而且一擋就是所有分支。
- 狀態：部分強制。缺口是 commit 前不掃暫存區。建議加一個掃暫存區的目標（`gitleaks git --pre-commit --staged`）進 `verify-fast` 或 `lefthook.yml` 的 pre-commit（兩者屬協調線）；在那之前，commit 之後、推送之前補跑一次 `make check-secrets-history`。
- 相關：L-028；憲法第 15 條

### L-301　跨 repo 的部署約定只寫成我方假設，測試也只驗我方假設，部署包版面整個對不上平台

- 日期：2026-12-08　發現於：審查代理（#62 第一輪，對照 aws-infra `main` 的 `infra/host/platform/tenant-deploy`）
- 症狀：#60 合併的部署包把單元檔、站台檔、備份腳本都放在壓縮檔根目錄，站台檔叫 `<專案>-site.caddy`、備份叫 `<專案>-backup.sh`；平台的 tenant-deploy 要 `quadlet/` 子目錄與根目錄的 `site.caddy`、`backup.sh`，沒有 `quadlet/` 就整包拒收。對照時又找到三件同類：秘密名稱寫成 `<專案>-<名稱>`，平台建的是 `<專案>_<名稱>`、名稱只收英數與底線；在 macOS 打包會夾帶 `._<檔名>`（bsdtar 把延伸屬性存成 AppleDouble 項目，自己的 `tar -t` 列不出來，Ubuntu 的 GNU tar 解得出來，本機實測現行部署包有 7 個），平台擋 `quadlet/` 裡的隱藏檔；README 說 edge-caddy 的全域設定不設 `trusted_proxies`，平台實際是只信任 Cloudflare 網段、讀 `CF-Connecting-IP`。拿部署包到主機模擬器實際部署時，再抓到一件：README 假設「podman 支援 `HealthCmd=` 的 JSON 陣列」，`check.sh` 也要求 JSON 陣列，但 podman 5.7 把一個元素的陣列 `["/app/bin/healthcheck"]` 當成交給 `/bin/sh -c`，沒有 shell 的映像永遠不健康，第一次部署在等新位子健康時逾時失敗。
- 根因：跨 repo 的約定（部署包版面、秘密命名、edge-caddy 設定）在我方只寫成 README 的「待對照平台說明的假設」，`check.sh` 與 `check.test.sh` 照這份假設寫：測試驗的是「部署包符合我方的假設」，不是「平台收得下」。平台的程式與文件早就在 aws-infra `main`，卻沒有一步去對照；列出假設清單反而成了「已經考慮過」的訊號。
- 為什麼沒有更早被抓到：部署包只被我方自己的檢查驗過，平台那一端要等合併後第一次部署才會碰到；aws-infra 有主機模擬器，但沒有拿部署包去跑。`._` 這一項連我方的 `tar -t` 都看不到。健康檢查那一項，我方的冒煙測試用 `podman exec` 直接跑健康檢查程式，沒經過 `--health-cmd` 的解析。
- 修正：#62（`b/deploy-pipeline-3`）：範本改成部署包的版面，`build.sh` 照目錄結構產生、打包設 `COPYFILE_DISABLE=1`；`check.sh` 加版面、隱藏檔、符號連結與秘密名稱的檢查；README 的假設清單逐條對照 tenant-deploy 與 `docs/host-platform.md`，改成附依據的「和平台的約定」；`site.test.sh` 改用平台形狀的全域設定實跑；範本改成 `HealthCmd=CMD /app/bin/healthcheck`；部署包拿到 aws-infra 的主機模擬器實際部署（第一次部署、同一包重部署、換位子、每日備份）。
- 強制手段：`deploy/bundle/check.test.sh` 的 `layout`（解開 `build.sh` 實際打出的壓縮檔，比對根目錄與 `quadlet/` 的檔案清單、掃 `._` 項目；測試先替檔案加延伸屬性，拿掉 `COPYFILE_DISABLE=1` 就紅）與「沒有 quadlet/」「單元檔放在根目錄」「quadlet 裡有 ._ 檔」「有符號連結」「秘密名稱用連字號」各案；健康檢查寫成一般字串、一個元素的 JSON 陣列、`["CMD",…]` 三案；`deploy/bundle/check.sh` 的版面、秘密名稱與 `HealthCmd` 寫法檢查；`deploy/bundle/site.test.sh` 的 orange、gray、loose 三種全域設定。
- 狀態：部分強制。缺口：檢查是我方照平台現在的程式另寫一份，平台改約定時不會自動跟上；平台那一端的實際行為只有手動跑的主機模擬器與第一次部署驗得到。完整做法是 CI 拿 aws-infra 釘版的 tenant-deploy 或主機模擬器驗部署包，跨兩個 repo，列在 #62 說明的後續事項。
- 相關：L-001（依記憶寫外部事實，不查現況）；`deploy/README.md`「和平台的約定」

### L-302　以為 add-mask 能遮住用 vars 傳的部署識別碼，但步驟標頭在遮蔽之前就把原值印出來

- 日期：2026-12-08　發現於：審查代理（#62 第一輪）
- 症狀：`image.yml` 與 `release.yml` 的部署 job 用 repo 變數傳角色 ARN、倉庫網址、儲存桶、主機 ID，第一步用 `::add-mask::` 遮蔽它們。但 GitHub 在每個步驟開頭印的標頭會列出 `env:` 與 `with:` 的值，遮蔽步驟自己的標頭就在遮蔽生效之前印出原值；角色 ARN 與倉庫網址含帳號編號，會進公開 repo 的執行紀錄（憲法第 15 條）。
- 根因：把「值不寫進檔案」和「值不進紀錄」當成同一件事。repo 變數本來就是公開的設定，GitHub 不遮蔽；`add-mask` 只管它生效之後的輸出。遮蔽寫在 workflow 裡、靠每個 job 記得做，而傳值的那一刻（標頭）不在它的範圍內。
- 為什麼沒有更早被抓到：這些 job 只在 `main` 上跑，PR 上看不到實際紀錄；`check-workflow-secrets.sh` 只看 `secrets.` 的引用，沒有規則說哪些值不能走 `vars.`。
- 修正：#62（`b/deploy-pipeline-3`），D-2026-12-08-B-02：九個部署識別碼改成 repo secrets（標頭顯示 `***`），`AWS_REGION` 留在 vars；預備環境的開關改成 repo 變數 `ARCADE_NEXT_DEPLOY_ENABLED`（job 層級的 `if` 讀不到 secrets）。由秘密衍生、GitHub 不會自動遮蔽的值（登錄位址、單一租戶網址）由 `deploy/ci/deploy-ids.sh` 遮蔽，它同時在少了 secrets 時列出缺的名稱並失敗。
- 強制手段：`scripts/check-workflow-secrets.sh` 擋下用 `vars.` 或 `vars[…]` 讀允許清單裡的秘密名稱，以及結尾是 `_ROLE`、`_REPOSITORY`、`_BUCKET`、`_HOST_ID`、`_HEALTH_URLS` 的名稱；`scripts/check-workflow-secrets.test.sh` 的五案（先對舊腳本跑紅）；`deploy/ci/ci.test.sh` 的 secrets 各案（缺名稱要列出、衍生值要遮蔽、遮蔽指令以外的輸出不含值）。
- 狀態：部分強制。缺口：名稱不像部署識別碼、又不在允許清單的新值，檢查分不出它該不該是秘密；`deploy-ids.sh` 要每個 job 自己呼叫，沒有檢查確認用到 secrets 的 job 都有這一步。
- 相關：D-2026-12-08-B-02；憲法第 15 條；`deploy/README.md`「要先有的 repo secrets 與 repo 變數」

### L-303　放寬允許清單時，長效金鑰的檢查原本靠它兜底的洞露出來：金鑰名單與名稱比對都區分大小寫

- 日期：2026-12-08　發現於：審查代理（#62 第二輪 M-2，資安建議 2）
- 症狀：L-302 的修正把九個部署識別碼加進秘密允許清單後，`run: aws configure set aws_access_key_id "${{ secrets.DEPLOY_BUCKET }}"` 通過 `check-workflow-secrets.sh`；改之前的腳本擋下它，只因為 `DEPLOY_BUCKET` 不在允許清單。同一類：`vars.arcade_next_push_role` 擋不到；B 線修的時候再找到 `${{ SECRETS.X }}` 與 `toJSON(Secrets)` 也擋不到（允許清單與不具名取用兩道檢查都只認小寫的 `secrets`）。
- 根因：長效金鑰的名單、`secrets` 與 `vars` 的比對都區分大小寫，但 AWS CLI 的設定鍵是小寫，GitHub 的運算式也不分大小寫（字串比較有出處；context 與屬性名不分大小寫是兩份審查與 B 線的推論，沒有在 GitHub 上實跑）。小寫寫法原本靠「名稱不在允許清單」兜底，放寬允許清單時沒有回頭看其他檢查是不是靠它。
- 為什麼沒有更早被抓到：測試案例全是大寫寫法，也沒有「借允許的名稱傳長效金鑰」的組合。
- 修正：#62（`b/deploy-pipeline-3`）：金鑰名單與 `vars.` 規則改成不分大小寫比對；具名的 `secrets.<名稱>` 不分大小寫地抓（大小寫和允許清單不同就當成不在清單），不具名取用先轉小寫再比。
- 強制手段：`scripts/check-workflow-secrets.test.sh` 新增五案：小寫的 `aws configure` 寫法、大小寫混寫的金鑰名、小寫的 `vars.` 名稱、大寫的 `SECRETS.` 取用、`toJSON(Secrets)`；放在改之前的腳本上 5 處失敗。檢查本身在 `scripts/check-workflow-secrets.sh`。
- 狀態：部分強制。缺口：這是比對 workflow 文字的檢查，有寫入權限的人刻意繞開還是擋不住。已知的寫法：拆開寫法（用變數組出設定鍵）；金鑰名或整份憑證放在秘密的值裡，寫進 `$GITHUB_ENV` 或 `~/.aws/credentials`（檢查看不到秘密的值）；名單沒有的設定方式（例如 `aws configure import`、`credential_process`）；workflow 呼叫的 `.sh`（只掃 `.github/workflows/` 與 `.github/actions/` 的 YAML）。部署識別碼也還沒限定只能出現在 `image.yml`、`release.yml`（第二輪審查列為追蹤項目）。
- 相關：L-302；憲法第 15 條

### L-700　掛在框架上的事件沒有被框架轉發，處理函式寫了等於沒寫

- 日期：2026-12-09　發現於：審查代理（#68 第一輪架構審查）
- 症狀：按住連射時觸控被系統取消（來電、系統手勢、通知下拉），沒有手指在畫面上也一直開火扣籌碼；之後的點擊停不下來，也不能重新瞄準。
- 根因：取消的處理掛在 PixiJS 的 `stage.on('pointercancel')`，但 PixiJS 8.23.0 的 EventSystem 只向瀏覽器註冊 pointerdown、pointermove、pointerup、pointerleave、pointerover，這個處理從來不會執行。型別檢查接受這個事件名，看不出差別。
- 為什麼沒有更早被抓到：改之前放開才開火，收不到取消沒有後果；改成按住連射後，「收不到放開」才變成一直開火，而測試只走正常的按下與放開。
- 修正：#68（`m/hold-to-fire`）：直接在 canvas 上聽瀏覽器的 `pointercancel`。
- 強制手段：`games/memory-rush/web/e2e/mobile.spec.ts`「觸控被系統取消」：真的送 touchCancel，沒有手指時不能再開火，之後點一下只開一發；放在改之前的程式上失敗（取消後 1 秒多開 4 發）。
- 狀態：部分強制。缺口：只守住這一種事件；之後在 PixiJS 上新掛別的事件名，沒有檢查會核對它有沒有被轉發。
- 相關：L-701；`games/memory-rush/docs/art-direction.md` §8

### L-701　按著的鍵在半路換了接收者，放開時按到新出現的按鈕

- 日期：2026-12-09　發現於：M 線（#68，在改之前的程式上用 L4 重現）
- 症狀：對局中按著空白鍵撐到結算，放開那一下打開了「我要驗牌」。
- 根因：「這個鍵正按著、歸開火」沒有被記住；每個鍵盤事件各自看當下的焦點與階段。結算面板一出現就把焦點移到自己的按鈕，同一次按壓的後半段（自動重複與放開）就變成在按那顆按鈕。
- 為什麼沒有更早被抓到：測試都用測試鉤子開火，沒有用真的鍵盤按著跨過階段切換。
- 修正：#68（`m/hold-to-fire`）：對局中按下的空白鍵，一路到放開都歸開火；結算面板要等玩家停手才能按（第一版只等 1 秒，按著撐過 1 秒才放開、或一直連點，照樣會按到，審查代理在 #68 抓到）。
- 強制手段：`games/memory-rush/web/e2e/verify-seed.spec.ts`：面板出現前按下真的空白鍵一路按著，接著在「再來一局」上按住滑鼠，兩者放開都不能按到；只等 1 秒的版本上失敗。連點由 `games/memory-rush/web/src/state/result-guard.test.ts` 守住，不靠機器快慢（L-040）。
- 狀態：已強制。
- 相關：L-700、L-040；`games/memory-rush/docs/art-direction.md` §8

### L-702　「連線可疑就重連」不看現在是不是已經在重連，重連額度瞬間用完

- 日期：2026-12-09　發現於：審查代理（#68 第一輪介面審查）
- 症狀：一直開火時斷網 3 秒，恢復後接不回，直接被踢回大廳。改之前每 400 毫秒或更快連點就會發生，按住連射之後變成一般玩法就會遇到。
- 根因：開火確認逾時和看門狗是兩個各自判斷「連線可疑」的來源，都直接叫 `reconnectNow`，而它不看目前的連線狀態。斷線前送出的幾發在重連期間陸續逾時，每兩發叫一次，每次都跳過退避、用掉同一局五次額度的一次。
- 為什麼沒有更早被抓到：斷網的 L4 沒有在開火；單元測試只測看門狗這一個來源。
- 修正：#68（`m/hold-to-fire`）：`reconnectNow` 只對接上的連線有作用，檢查放在連線自己身上，之後新增的來源也不用記得先問。第一版只看「接上了」，接上到快照抵達之間的舊逾時還會多用一次（追蹤單 #69），#73 改成這條連線的快照到了才有作用；看門狗不受這個限制。
- 強制手段：`games/memory-rush/web/src/net/connection.test.ts`「已經在重連時再說連線可疑」「重連剛接上、快照還沒到」，放在改之前的程式上失敗；`games/memory-rush/web/e2e/reconnect.spec.ts` 的斷網 3 秒多跑一次全程按住連射。
- 狀態：已強制。
- 相關：`games/memory-rush/docs/spec/netcode.md` §6、§9

### L-036　數學複核的結論取全檔第一個含「結論：」的行；三版修法都在猜 Markdown 怎麼渲染，每一輪審查換一批寫法

- 日期：2026-12-09　發現於：#50 資安審查（建議 1）；#54、#66 三輪審查
- 症狀：複核紀錄裡引用一句「前次結論：通過」、本次其實不通過時，規章檢查判成具備；結論寫「通過，但有兩項必須修」也判成具備，而 math-reviewer 規定必須修為 0 才算通過。之後三版修法（讀摘要行、只認標題行並跳過區塊與註解、判擋寬鬆判通過嚴格）每一版都被找到「人看到的和程式讀到的不同」的新寫法，同一天兩份紀錄還會挑到舊的。
- 根因：要檢查的是「這一輪複核的結論」，存檔卻沒有規定機器讀哪裡，檢查只好在整份 Markdown 裡找，等於重寫一部分渲染器；要列舉的寫法沒有盡頭，規則也複雜到說明寫不準。
- 為什麼沒有更早被抓到：測試的範例是自己手寫的，反例只涵蓋寫程式的人想得到的寫法；沒有同一天多份、輪次超過 9 的案例。
- 修正：不判讀 Markdown（裁決 [D-2026-12-09-Z-07](decisions/2026-12-09-Z-07.md)）。最新一份的第一行（去掉檔頭 BOM 與行尾空白、tab、CR 後）逐位元組等於「## 數學複核結論：通過」，而且第一行以外沒有別的行以「## 」開頭（行首空白不計）。最新一份先比檔名日期，同一天比 -r<輪次> 的數值（-r 要小寫、數字後面要緊接「-」或「.」，有多個取第一個符合的；其他寫法輪次算 0）；並列、數字開頭但日期格式不合、符號連結或非一般檔都不算。防誠實的疏失，不防刻意偽裝。
- 強制手段：`scripts/check-game-conformance.test.sh` 的「數學複核」區塊。
- 狀態：部分強制。缺口：第一行以外的內文、引用、清單、其他層級或寫法的標題都不讀；檔名不是數字開頭的不讀；日期寫成未來的檔會一直是最新；輪次寫成別的樣子（含大寫 -R）算 0，同一天可能挑到舊的；結論真不真由審查看。
- 相關：憲法第 14 條；`.claude/agents/math-reviewer.md`；L-034

### L-035　能力宣告檢查讀 game.mk 的字面，make 卻取最後一次求值；第一版改成另外模擬 include 仍然不是各層走訪的那一份

- 日期：2026-12-08　發現於：追蹤單 #51（#45 的審查），F0 在 #50 之後收；#53 第一、二輪資安審查指出第一版與第二版修法的縫
- 症狀：`check-game-caps.sh` 只讀 `game.mk` 第一個 `CAPS_<id> :=` 那一行，make 取的是最後一次賦值。在 `game.mk` 末尾加一行 `CAPS_<id> :=`（或 `+=`、`override`、在別款的 `game.mk` 裡改這款的），L1、L2 等層就安靜變成不走訪，檢查卻照樣通過。第一版修法（暫時的 makefile 只 include `game.mk` 再印結果）仍有洞：根 Makefile 在 include 之前設的 `GAME_DIR`、`SHELL` 等變數它沒有，條件式在兩邊走不同分支；`game.mk` 可以給暫時的目標加配方印假行，或偵測自己正在被檢查。第二版把守門搬進根 Makefile 後，「該有哪些遊戲」仍由 `GAME_SET`、`GAME` 決定，而這兩個在 include 之前設好、`game.mk` 改得到：末尾加 `GAME_SET := yes`、`GAME :=`、`GAMES :=` 三行，守門與各層一起變空，檢查印「0 款都和目錄樹一致」、結束碼 0。
- 根因：「這款有哪些層」的真相是各層實際走訪用的 `GAMES_<能力>`，檢查卻在別處另外算一份；而「要檢查哪幾款」也交給同一份可被 `game.mk` 改寫的變數決定，兩邊都由 `game.mk` 決定時，比對永遠一致。只要檢查和各層不在同一次 make 解析裡、或比對的基準由被檢查的東西決定，`game.mk` 就有空間讓兩邊看到同樣的假象。
- 為什麼沒有更早被抓到：L-031 的測試只驗「宣告和目錄樹不一致」，所有案例的 `game.mk` 都只有一行宣告，沒有人試過「宣告被後面的行改掉」，也沒有人試過「game.mk 用根 Makefile 的變數或目標當條件」或「改寫根 Makefile 決定檢查範圍的變數」。
- 修正：守門搬進根 Makefile，每次 make 解析時都跑，核對的就是各層即將走訪的 `GAMES_<能力>`（補上 `GAMES_server`）；不一致就 `$(error)`。`GAMES_*`、`games_with`、對照表用 `override` 賦值。要核對的清單：`GAME` 來自命令列或環境變數時是那一款，否則是全部 `games/*/`。`GAMES` 和它不同就失敗；沒指定 `GAME` 時，`game.mk` 只改或匯出 `GAME`、不動 `GAMES`，這裡看不出來（見「狀態」的缺口）。`scripts/check-game-caps.sh` 只用乾淨的環境叫 make 跑一次 `caps-check`，成功時輸出必須剛好是「款數等於目錄裡的遊戲數」那一行，拒絕「0 款」。訊息裡不再有「；」，一條問題只印一行。
- 強制手段：`scripts/check-game-caps.test.sh`（末尾空宣告、加號賦值、override、跨檔清空、接續行、語法錯誤、用 GAME_DIR 當條件清空、清空 GAMES、配方印假行、只在目標是 caps-check 時才宣告完整、解析時印雜訊、沒有 game.mk 的遊戲被別款設了 CAPS、三行清空 GAME_SET、GAME、GAMES（同時驗 make -n verify-l1 與 verify-l2 也失敗）、GAME_SET、GAME、GAMES 一起改成只剩一款、override GAME 與 GAMES、命令列指定一款的正當用法、沒有 Makefile、沒有遊戲目錄、找不到 make 各一案；另有條件式沒成立、求值結果不變、`override GAMES_sim :=` 被蓋回來各層照樣走訪的案例必須通過）。
- 狀態：部分強制。檢查兩件事：宣告和目錄樹一致、`GAMES` 和要核對的清單一致。`game.mk` 是會執行的 make 程式，刻意繞開擋不住，擋不到的寫法也不只列出的這些。缺口都接追蹤單 #52 第 2 項（Makefile 與 `game.mk` 只派綜合審查）：沒指定 `GAME` 時，`game.mk` 只改或匯出 `GAME`、不動 `GAMES`，守門照樣通過，`make fuzz` 會換款，讀 `GAME` 的腳本只查一款；`game.mk` 若直接覆寫某一層的規則或目標（例如給 `l1-sim-<id>` 另一份配方）、寫 `.IGNORE:`、把 `SHELL` 設成 `true`，各層會安靜變綠，檢查看不到；`game.mk` 能改寫根 Makefile 在 include 之前設的任何其他變數；解析時改動標誌檔或 `$(shell)` 動手腳；刻意連守門自己用的變數也用 `override` 改掉的 `game.mk`。repo 以 GNU make 4.x 為準（`.SHELLFLAGS` 在 3.81 不生效，本來就是），檢查與測試在 3.81 也能跑只是相容性確認。
- 相關：L-031；追蹤單 #51、#52

### L-703　把「收到放開的事件」當成放開的唯一依據，瀏覽器少送一個就一直開火

- 日期：2026-12-09　發現於：審查代理（#68 第二輪審查，追蹤單 #69）
- 症狀：按住左鍵連射時按下右鍵、先放左鍵，左鍵已經放開還在開火扣籌碼。macOS 按著空白鍵連射時按下 Option、再放開空白鍵，也一樣。
- 根因：「按著」只靠 pointerup 結束。同時按兩顆滑鼠鍵時，瀏覽器只在第一顆按下、最後一顆放開時送 pointerdown、pointerup，中間的變化是 `buttons` 變了的 pointermove。空白鍵則是用字元（`key`）認，按著 Option 時同一顆鍵的字元變成不換行空白，放開的事件送了卻認不出來。L-700（觸控被取消）是同一類：放開的事件少一個，狀態就卡住。
- 為什麼沒有更早被抓到：L-700 只補了那一種收不到的情況，沒有回頭問「還有哪些情況收不到放開」。
- 修正：#73：指標一動就核對主要按鍵還在不在 `buttons` 裡，不在就當成放開；空白鍵與 Enter 改用實體鍵（`code`）認。
- 強制手段：`games/memory-rush/web/e2e/hold-fire.spec.ts`「放開的事件少了一個也會停火」，放在改之前的程式上失敗（放開左鍵後 1 秒多開 5 發，放開空白鍵後多開 4 發）；`games/memory-rush/web/e2e/verify-seed.spec.ts` 用同一種放開，結算的按鈕要照樣開放。
- 狀態：部分強制。缺口：守住的是列得出來的情況（觸控取消、兩鍵交錯、Option 加空白鍵、失焦、轉直向）；還沒想到的收不到放開，沒有檢查會發現。
- 相關：L-700；`games/memory-rush/docs/art-direction.md` §8

### L-704　同一個畫面回饋代表好幾種原因，玩家讀成最常見的那一種

- 日期：2026-12-09　發現於：審查代理（#68 第二輪審查，追蹤單 #69）
- 症狀：網路抖動大時按住連射，有幾發被伺服器以太快退回，押注鈕跟著抖；玩家會以為籌碼不夠。
- 根因：押注鈕抖動在本地是「籌碼不夠，改押注」的提示，伺服器退回時卻不分原因一律抖。連點時代很少太快被退，按住連射之後變得常見，兩種意思才打架。
- 為什麼沒有更早被抓到：L4 只驗被退的那一發有回滾，沒有驗畫面上給了什麼回饋。
- 修正：#73：太快被退只播熄火，不抖押注鈕；其他原因照舊。
- 強制手段：`games/memory-rush/web/e2e/reject-rollback.spec.ts`：太快被退不抖、押注不合法被退才抖；放在改之前的程式上失敗。
- 狀態：部分強制。缺口：開火一秒沒有回音（逾時）仍會抖押注鈕，一樣不是押注的問題；行為這次沒改。
- 相關：`games/memory-rush/docs/art-direction.md` §6

### L-705　腳本測試在 repo 外面叫 corepack，pnpm 一出新版 CI 就全紅

- 日期：2026-12-09　發現於：CI（main 的 l0-static）
- 症狀：沒有人改 pnpm，main 與所有 PR 的腳本測試卻一起失敗，訊息是專案鎖 12.26.0、實際跑的是當天剛出的 12.28.0。
- 根因：corepack 從目前目錄往上找 `package.json` 的 `packageManager` 決定 pnpm 版本，找不到就抓最新版；`pnpm -C` 是 pnpm 啟動之後才換目錄，對 corepack 沒有作用。腳本測試在誘餌 repo 裡跑（L-020），往上找不到，版本等於沒鎖。
- 為什麼沒有更早被抓到：最新版剛好等於鎖的版本時看不出來；開發用的 Mac 直接用 pnpm，不經過 corepack。
- 修正：#74：`check-bundle-size.test.sh` 先進到前端目錄再叫 pnpm。其他腳本測試逐支讀過，都先進到 repo 或它的副本才叫工具。
- 強制手段：`scripts/check-bundle-size.test.sh`：用假的 pnpm 從 repo 外面呼叫，往上要找到 repo 的 `package.json`；放在改之前的寫法上失敗。
- 狀態：部分強制。缺口：只守這一支；之後新增的腳本測試在誘餌目錄直接叫 corepack，要等鎖的版本落後最新版才會紅。
- 相關：L-020、L-024

### L-800　常駐程序裡以玩家輸入為鍵的記憶體結構，照「真帳本」的語意寫成只增不減

- 日期：2026-12-09　發現於：#77 的資安審查（列為已知限制，協調線比照老虎機同類問題要求修）
- 症狀：百家樂的記憶體帳本把每一筆扣款（含被拒的）、每一局的帳、每一位玩家的錢包都永久留著。有人每局換 100 個新玩家坐滿、每人用滿 64 個注單編號，牌桌與帳本的堆積就一直長：改之前的程式灌 250 局增加約 131 MiB，部署的容器只有 128 MB。獨立審查又找到牌桌這一側的兩條路：去重紀錄留著解碼後的整則訊息（連未知欄位，每則可到約 1 KB），而且每局筆數只按「每位玩家 64 個」限制，玩家離開就空出座位、同一局可以一直換人，筆數沒有上限。灌量改成同一局三波輪流進出、每則注塞到接近讀取上限之後，改之前的程式增加約 306 MiB。第一次修正之後（#81）的資安審查又找到兩條：新加的上界本身可以拿來擋正常玩家。全桌每局 6,400 筆的額度先到先得，別人輪流進出、送 0 積分的無效注（被拒也記入）就能在幾秒內灌滿，開局就坐著的玩家整局押不進去；限速的權杖桶綁在連線上，重連就重新給滿，擋不住。帳本到了玩家數上界時移除「最久沒動」的玩家，只在開局時替在座的人確認帳戶，所以同一局灌兩萬個新身分，就能把剛贏了一局、還坐在桌上的玩家移出帳本，餘額歸零後重新發一份。
- 根因：替身照規格裡平台帳本的語意寫（只增不改、任何時候都列得出每局的注、交易鍵永遠回第一次的結果），那是有持久儲存的帳本才付得起的保證；搬進固定記憶體的常駐程序時，沒有人替每個以玩家輸入為鍵的結構宣告上界與移除規則。牌桌的去重紀錄規格寫了容量（70,400 筆），但那個數字是從「座位數 × 每人上限」推出來的，程式只實作了每人上限，座位能輪替這件事讓推導不成立；每筆的大小也沒有被當成上界的一部分。這一類錯是「上界寫在規格的推導裡，程式只實作了推導的前提」，不是少一行刪除。第二輪的兩條是同一個縫的另一面：上界是共用的資源，先到先得就變成擋人的工具；「在座」這個狀態只存在牌桌，帳本靠開局時補一次確認去追，兩邊在一局之內會脫鉤。
- 為什麼沒有更早被抓到：契約測試與不變量只查對不對，不查留了多少；沒有任何測試在刻意灌的負載下量記憶體。第一版的灌量測試又照「坐滿就不能再進」的假設寫、每則注都是最小的訊息，剛好避開了牌桌的兩條路。第一次修正的測試只查「上界守得住」，沒查「上界被灌滿時正常玩家還能不能玩」，灌量裡也沒有一位從頭坐到尾、等別人灌完才押的玩家。
- 修正：帳本只留最近 12 局（託管已關閉、每注都已了結的局才忘，合計併入「忘掉的局」）、注的紀錄最多 100,000 筆（裝得下保留範圍加進行中的一局每局都被灌滿；滿了先提早忘局，再滿就拒絕、不留紀錄）、玩家最多 20,000 位（只移除不在座、沒有託管中注的玩家，先挑餘額仍是初始積分的，餘額記入「移出帳本」，守恆式多這一項）。入座與離座是帳本的動作（`Seat`、`Unseat`），和牌桌的進桌、離桌是同一件事，取代原本開局時補一次確認的做法。牌桌的去重紀錄另外數全桌每局的筆數（座位數 × 64）：開局在座的玩家各保留 64 筆，之後才入座的人共用剩下的，用完回 `BUSY`；每筆只記局號、`bet_id`、區、積分與結果。送出額度改成以玩家計、放在牌桌層，重連拿到同一份。規格 game-rules §6 寫明替身的保證只在保留範圍內成立、在座的玩家不移除，table §5 檢查 3「全桌額度」與 §8 寫明全桌的上限與速率。
- 強制手段：`games/baccarat/internal/table/flood_test.go`：`TestFloodStaysBounded` 刻意灌（座位輪替、訊息塞滿未知欄位）之後堆積增量不超過 40 MiB、每局記下的注單編號不超過座位數 × 64、只押一注的局每人的注都生效、從頭坐到尾每局最後才押的玩家每局都押得進去、積分守恆（放在第一次修正之前的程式上失敗：約 306 MiB；放在第一次修正上失敗：第 230 局坐著的玩家押不進去）；`games/baccarat/internal/ledger/memory_test.go`：`TestFullLedgerHeap` 填到每個上界時不超過 40 MiB，`TestEvictionOrder`、`TestNeverEvictsSeatedPlayer` 釘住移除的順序與在座不移除，其餘測試逐項釘住忘局、已忘局號的環狀紀錄與守恆；`games/baccarat/internal/table/ledgercap_test.go`：`TestRotationCannotStarveSeatedPlayers`（別人輪流灌滿全桌額度，開局就坐著的玩家照樣押得進去）、`TestLeavingKeepsOnlyUsedIDs`（離開時只留用掉的額度，同一局回來算後到的人）、`TestSeatedPlayerKeepsAccountMidRound`（同一局灌大量新身分，在座玩家的餘額不變、沒有重發積分）、`TestSeatedWatcherKeepsAccount`、`TestFullLedgerRepliesBusy`（帳本滿了回 `BUSY`、不寫錯誤日誌）、`TestLedgerBetCapCoversRetention`；`games/baccarat/internal/table/conn_test.go` 的 `TestRateBookPerPlayerAndBounded`（額度以玩家計、表有上界）、`TestSlowConsumerLeavesTable`（送出佇列滿被踢也會離座）與 `games/baccarat/internal/app/table_integration_test.go` 的 `TestReconnectKeepsRateLimit`（送太快被關線後重連，第一則就再被關線）；`games/baccarat/internal/ledger/ledgertest/ledgertest.go` 的不變量把移出帳本與忘掉的局算進去，契約多一條入座只發一次積分，正式上界的替身跑整套契約。灌量、輪流灌滿、局中移除、重連限速這四條放在第一次修正上都會紅；每一處修正逐一改回去時，都有測試會紅。
- 狀態：部分強制。缺口：只涵蓋百家樂的牌桌與帳本；其他遊戲與其他以使用者輸入為鍵的結構（例如每個來源位址的限流表、送出 Hello 之前的連線）沒有通用的檢查，靠審查與各遊戲自己的灌量測試。堆積預算量的是 Go 的堆積，不是容器的實際用量，沒有在真的容器裡、經過真的連線灌過。寫灌量測試時要照攻擊者能做的事寫（輪替座位、塞滿訊息），不是照正常玩家的用法；每加一個上界，同時要有一位正常玩家在灌滿的情況下照樣玩得到。帳本的守恆斷言信任實作自己回報的移出帳本與忘掉的局（不忘局、不移除的實作沒有宣告「這兩項應為 0」）；保留的 12 局是整本帳的，多桌時要重算；限流表以完整的 IPv6 位址為鍵，換同一個 /64 裡的位址就能拿到新的額度（改之前就有）。
- 補充（積分審查）：保留的局數原本沒有被釘住，改成 5 局測試照樣全綠；現在 `TestLedgerCatchesReuseBeyondTableDedupe` 釘住「牌桌忘了之後帳本多擋兩局」，`TestLedgerOnlySeesOpenRound` 用包一層的帳本逐筆確認扣款只屬於正在收注的那一局（帳本只認得最近 4,096 個已忘局號，這是它正確的前提）；移除玩家、提早忘局、因為滿了而拒絕的次數有指標（`TestLedgerMetrics`）。
- 相關：game-rules §6、table §3、§5（`DEDUPE_ROUNDS`）與 §8

### L-801　「先排入的先送到」靠兩條 channel 誰先到，關機時結果訊息有時被丟掉

- 日期：2026-12-09　發現於：#81 的 CI（l3-integration 紅在 `TestShutdownFinishesTheRound`）；第一版合併時就已不穩，積分審查與這個 PR 的第一版說明都記過
- 症狀：伺服器排空關機時，玩家有時收不到最後一局的結果，直接被 1001 關線。同一條測試在改動前的程式（f4fc661）跑 20 次失敗 2 次、在 cc36f6a 跑 20 次失敗 4 次，錯誤都是「等訊息時連線斷了：1001」；和這個 PR 的改動無關。
- 根因：連線的送出端用 `select` 同時等「送出佇列」與「關線指令」兩條 channel。排空時最後一局的結果、個人結果、停桌通知剛排進佇列，牌桌緊接著送出關線指令；兩邊都有東西時 Go 的 `select` 隨機挑一個，挑到關線就把佇列整個丟掉。「先發生的事先送到」是一個順序保證，程式卻把它交給兩條獨立的 channel 碰運氣，狀態（結果已經發生）和玩家看到的（連線先斷了）因此脫鉤。
- 為什麼沒有更早被抓到：整合測試走真的排空流程，失敗率約一到兩成，CI 有時綠、有時紅，被當成「重跑就好」；沒有任何測試在「佇列有東西、同時收到關線」這個交會點上直接斷言順序。
- 修正：關線指令帶一個「先送完佇列」的旗標，由一張表依關線原因決定（`sendQueuedOnClose`：目前只有排空關機）。送出端收到這種關線時，先依序送完已排入的訊息（整段共用一次寫出期限），才送關機通知並關線；其他原因（送太快、被取代、佇列滿、錯誤）照舊丟掉。kick 之後 offer 不再排入，所以佇列只會變短，送得完。規格 table §10 寫明。沒有用加長等待去掩蓋：測試的等待時間沒動。
- 強制手段：`games/baccarat/internal/table/conn_test.go` 的 `TestShutdownCloseSendsQueuedFirst` 把訊息排進佇列、先下關線指令、再啟動送出端，連做 20 次斷言每次都先收到全部訊息、順序不變、最後是 1001；順序沒有保證的實作每次有一半機會失敗，20 次全過的機率約百萬分之一（改之前的程式第 1 次就紅）。拿掉先送完、把排空關機從表上拿掉、只送一則就停，三種改法都紅。`TestShutdownFinishesTheRound` 修好後跑 40 次全過。
- 狀態：已強制（百家樂）。其他遊戲的連線層沒有查過有沒有同樣的寫法；之後抽到 `platform/wsconn` 時要帶著這張表與這條測試。寫「關線前要送到」的需求時，先問順序是不是放在同一條路上，不是靠兩條路誰先到。
- 相關：table §10；L-800（同一個 PR）

### L-1500　冒煙腳本的固定埠落在 Linux 臨時埠範圍，CI 偶發 bind 失敗

- 日期：2026-12-09　發現於：CI（main 2540f06 的 l3-integration，run 48244988123）
- 症狀：`make bot-py` 的伺服器起不來，log 是「listen admin: listen tcp 127.0.0.1:39090: bind: address already in use」，腳本等 10 秒後失敗；同一步在前一個 commit 是綠的，重跑多半會過。
- 根因：`scripts/bot-py-smoke.sh` 的基準埠 38080／39090 落在 Linux 預設的臨時埠範圍 32768–60999。連出去的連線（Postgres 服務容器、前一步的測試用戶端）拿的本機來源埠就在這個範圍，剛好是 39090 時，伺服器的 listen 就失敗。結構上的縫是：埠號清單散在各腳本裡各自寫死，沒有任何地方規定「固定埠不能放在臨時埠範圍」。log 只留下撞埠這一行，看不出是誰占著 39090（推論，沒有在 CI 上重現）；前一步的測試程序殘留也會得到同樣症狀，下面的修法對兩種都有效，因為兩者的前提都是「固定埠剛好被占」。
- 為什麼沒有更早被抓到：撞上要剛好抽到那個埠，機率低；本機是 macOS，臨時埠範圍是 49152 以上，這兩個埠不在裡面，永遠不會撞。
- 修正：`scripts/lib/games.sh` 的 `port()` 只給 1024–32767（含 PORT_OFFSET），超出就失敗並說明原因；新增 `local_addr`，腳本用 `$(local_addr 基準) || exit 1` 取位址。bot-py 改用 27080／27090；loadtest 本來就在範圍內（28080／29090），一併改走 `local_addr`，位移推出範圍時會停下而不是給出會撞埠的值。
- 強制手段：`scripts/ports.test.sh`：掃 `scripts/*.sh` 的每個 `port`／`local_addr` 基準（加上 1000 的位移後仍在 1024–32767、彼此不重複）與寫死的 `127.0.0.1:<五位數埠>`，並直接測 `port()` 的邊界；放在改之前的腳本上，第一案與三個邊界案為紅。
- 狀態：部分強制。缺口：`MR_SMOKE_ADDR`、`MR_L5_ADDR` 等環境變數明確指定的位址不檢查；Go 程式與 Playwright 設定裡的埠（18080／19080 在範圍內）不在掃描內；`make dev` 的 Postgres 容器埠 55432 落在臨時埠範圍，只在本機起容器時用，CI 用服務容器的 5432。
- 相關：L-020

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
- 修正：v1 公開頁面不放任何真人資料，也不放和真人同房的 bot；只放演練的 bot，逐款開放、預設關閉，開關記錄開放時刻與允許的部署版本，只公開開放後才開始、全部資料都在允許版本上的演練；公開頁的查詢終點不晚於判斷用的 `complete_until`，判斷出錯就不公開（`platform/opsmetrics/SPEC.md` §11、ADR-0002 決策 8）。為了公開真人資料加的規則（日桶、只放已完成的日子、單一固定形狀、人數門檻、互補隱藏、凍結）全部刪除。要公開真人統計，需要另一份設計（例如加噪）並經擁有者同意。
- 強制手段：§11 的 L3 斷言：經公開入口的任何請求，回應裡沒有 `player_kind = HUMAN` 的列，也沒有和真人同房的 bot 的列；另用「1 位真人加 3 個補位 bot」與「1 位真人加 1 個演練 bot、該款未開放」的資料各造一次。演練列逐款開放、預設關閉，開放條件是該款通過 §9「演練與真人不同房」的契約測試，而且這條測試持續作為該款 CI 的必要檢查，之後改配對或設定時仍會擋；另有 L3 斷言：開放前與真人同房的演練、有資料來自清單以外版本的演練、開放前很久用過同一編號的演練，都不會上公開頁；清單以外版本的資料落在 `complete_until` 之後時看不到；判斷出錯時沒有任何列。違反 §4 四條性質的補寫（繞過遊戲的寫入路徑）由每次刷新的重算擋下，這是縱深防禦，不是正常流程。斷言隨後台程式一起寫。
- 狀態：部分強制
- 相關：ADR-0002、驗收 F4

### L-603　保證寫得比撐住它的機制寬：「之前的資料不會再變」靠的是看得到的事與時間假設

- 日期：2026-12-08　發現於：PR #18 的五輪流程審查
- 症狀：`complete_until` 的定義寫「之前的資料已經全部落庫、不會再變」，每補一次機制，就找到一類撐不住的寫入：
  - 第一輪：只算結算、退款與帳本，在線取樣、工作階段、用戶端回報等依時間產生的資料沒有任何機制；§11 又把「開放前的在線取樣晚寫」當成正常流程，兩節互相矛盾。同一輪也發現公開頁顯示的範圍超出開放判斷看得到的範圍。
  - 第二輪：補上的落庫水位用「寬限不短於最長寫入交易時間」這個時間假設，卻沒有任何機制限制交易時間，停頓的交易恢復後照樣提交；結算的「已決定、未落庫」要資料庫裡已有痕跡才看得到，執行個體在寫進任何東西之前斷線，過了最長落庫延遲界線就越過它，之後補寫沒有東西擋。
  - 第三輪：「被拒的結算交給恢復流程」只接住「寫的人已下線」，租約過期卻還沒被標下線、或時鐘落後讓結算早於水位時，押注卡在未決；同一段又寫「時鐘偏差只會少算」，兩句互相矛盾。恢復流程只看遊戲紀錄，帳本已入帳時會再退一次。「同一快照」的契約測試把鉤子放在碰不到錯誤拆法的位置，對正確實作反而會紅。
  - 第四輪：新加的「只有負責者能寫結算或退款」把恢復流程自己擋掉；恢復流程沒確認押注真的扣過款，先寫押注紀錄、還沒扣款就當掉時會退一筆沒扣過的錢；同一快照測試在照常的設定下，錯誤實作也會被第一項壓住而通過。
  - 第五輪：恢復流程的處理範圍寫成「還沒有任何結果」，把「已結算、只差入帳」排除，補送入帳那一支走不到；人工補寫的是結算紀錄，負責者例外卻只涵蓋退款與撤銷。新縫都出在上一輪新加的句子之間。協調線從第六輪起收斂：必須修只收「改動本身造成的矛盾」與「讓 §9 斷言照字面無法成立的寫法」，其他缺口進 §10 實作階段要求。
  - 第六輪：程式審查又找到一條新縫（第五輪加的「已扣款」檢查擋住恢復流程的退款）；同時的架構審查判定問題在結構：這套機制有三個確定的使用者卻沒有歸屬模組、只照 PostgreSQL 的鎖語意寫（老虎機用 MongoDB）、押注的狀態用旗標加巢狀條件拼出，和百家樂既有的轉移表兩套並存，還和「百家樂發牌之後不作廢」字面衝突。
  - 拆分後（PR #55 第一輪）：#42 補的「不倒退」用回應收到的先後比較，和性質 3「界線在讀取點就定」放在一起時，重疊的請求會讓晚取讀取點的請求先回，守規矩的遊戲被標「界線倒退」。新加的性質只對照了出問題的那一條，沒有和既有的性質兩兩走一遍時間軸；改成以請求區間判先後（`platform/opsmetrics/SPEC.md` §4）。同一輪也發現帳本對帳的孤兒判定預設每款遊戲都存逐注紀錄，百家樂作廢局沒有，照字面永遠對不上：寫跨遊戲規則時沒有逐款對照已合併的規格。
- 根因：一句保證涵蓋所有寫入，撐住它的卻是「資料庫裡看得到的事」與「事情會在多久內做完」的假設；停頓與斷線正好讓兩者都不成立。「判斷用的資料範圍」與「顯示的資料範圍」又各自定義，沒有綁成同一個值。更深一層：介面規格同時寫「要保證什麼」與「怎麼做到」，跨遊戲的押注生命週期被寫成一款儲存的散文，每補一條規則就多一組要互相對照的句子。
- 為什麼沒有更早被抓到：契約測試只測帳本卡住時界線會停，沒有一條讓寫入在檢查之後停頓、或在留下任何痕跡之前停頓；§11 的審查都在問判斷對不對，沒有比對判斷與顯示看的是不是同一段資料。第三輪的同一快照測試寫好之後，沒有拿正確實作與要抓的錯誤實作各走一遍時間軸；第四輪補上之後，仍沒寫明讓錯誤實作失敗所需的設定。新加的限制（只有負責者能寫）沒有回頭對照既有的例外路徑（恢復流程）；第五輪同樣是新加的範圍條件沒有對照同一段裡的分支。每一輪都只修當輪指出的縫，沒有人問「為什麼新縫總是出在同一節」：**連續幾輪的新縫都出在同一節時，停下來查結構**，不要再補一輪句子。
- 修正：依裁決 D-2026-12-08-Z-01 拆分。統計介面規格 §4 只留四條與儲存無關的性質（界線之前的查詢重跑相同、之後不會有早於界線的寫入生效、資料與界線來自同一個讀取點、界線不倒退），§9 每條各一條黑箱測試並寫出會讓它失敗的錯誤實作；共用機制就緒前，通不過測試的遊戲把界線回成 0，只會少顯示。落庫水位、寫入守門、自己標成下線、恢復流程與封存的原文照搬到 `docs/adr/0004-bet-lifecycle-and-completeness.md` 草稿，由 P 線改寫成轉移表、對上各遊戲的狀態機、列替代方案。§11 公開頁的查詢終點取同一次判斷的 C，判斷出錯就不公開，顯示後再判斷一次（`platform/opsmetrics/SPEC.md`）。
- 強制手段：規格 §9「完整界線」的四條黑箱性質測試（重跑相同、不會有晚到的資料、同一個讀取點、不倒退，涵蓋帳本卡住、退款重試、寫入停頓後恢復或當掉、多執行個體、重啟等情境）與過渡規則的斷言、§11 的 `d5` 與「C 不晚於開放時刻」的 L3 斷言；測試程式隨 `platform/opsmetrics` 的 Go 程式一起寫（ADR-0003 之後）。「同一節連續出新縫就查結構」沒有機器擋，靠審查流程。
- 狀態：部分強制（目前只有規格裡的測試清單）
- 相關：L-017（宣稱做不到，實際只擋一半）、L-600、L-602

<!-- 新條目加在這裡，編號遞增，不重用 -->
