# 同步規格（netcode）

伺服器權威、20 Hz 確定性模擬。用戶端只做三件事：估計伺服器時間、把伺服器事件套用到本地鏡像狀態、對自己的子彈做輕量預測。
訊息格式見 [protocol.md](protocol.md)；規則數值見 [game-rules.md](game-rules.md)。

## 1. 設計總覽

| 決策 | 內容 | 理由 |
|---|---|---|
| 權威 | 所有判定（開火是否成立、命中、擲骰、派彩、行情、分數）只在伺服器 | 防作弊；用戶端被改也只影響它自己的畫面 |
| 確定性 | `sim` 是純函式：`(seed, 輸入序列) → 狀態`，定點整數、查表三角、計數器式 PRF | 可重播、可驗牌、可做黃金回歸 |
| 只送「原因」不送「位置」 | 目標只送 `Spawned{path_id, spawn_tick}`；子彈只送 `BulletFired{angle, fire_tick}`；位置由公式算 | 頻寬與目標數無關；雙方不會因取樣不同而漂移 |
| 事件幀 + 定期全量快照 | 每 tick 一則 `Frame`；每 20 tick 一則帶雜湊的 `Snapshot` | 事件幀小；快照提供自我修復與重連 |
| 碰撞只在伺服器 | 用戶端不做命中判定 | 少一份必須逐位元一致的實作 |
| 延遲渲染時間軸 | 世界畫在「估計伺服器時間 − D」 | 事件在畫到之前就已收到，子彈消失與命中特效對得準 |

## 2. 一個 tick 的規範處理順序

`sim.Step(inputs)` 把狀態從 tick `t` 推進到 `t + 1`。順序是規範的一部分，改動等同改規則（需 `rules_version + 1`）。

1. **輸入**：本 tick 收到的開火依 `(seat, client_seq)` 遞增排序後逐一驗證（條件見 game-rules §4）。
   接受 → 建立子彈（`bullet_id = next_bullet_id++`、`fire_tick = t`）、扣押注、事件 `BulletFired`；拒絕 → 私下回 `FireRejected`（不進 `Frame`）。
   不論接受與否，`last_client_seq` 都前進到該值；因 `STALE_SEQ` 被拒的除外（那個值不大於現值，前進會變成倒退）。
   開局前與結算後（階段不是 PLAYING／BOSS）`Step` 不執行：這段時間的開火由 `room` 直接回 `FireRejected(NOT_PLAYING)`，不進 `sim`、不進重播，`last_client_seq` 不變。
2. **生成**：`spawn_tick == t` 的目標進場，順序為（波次遞增、成員遞增），最後才是 Boss；事件 `Spawned`。
3. **移動與命中**：子彈依 `bullet_id` 遞增逐顆處理——對「此刻仍存活」的目標做 `[t, t+1]` 區間的掃掠，取最早命中者，**立刻**擲骰結算（事件 `Hit`）。
   先處理的子彈若擊殺目標，後處理的子彈就打不到它，會繼續飛。
4. **到期**：年齡達 160 tick 的子彈退還押注（事件 `BulletExpired`）；年齡達路徑時長的目標靜默移除。
5. **行情**：算出 `P(t+1)`；若有事件在 `t+1` 開始，發 `MarketNews`。
6. **階段**：`t+1 == 1200` 發 `PhaseChanged(BOSS)`；`t+1 == 1800` 退還所有飛行中子彈（各發 `BulletExpired`）、算分、發 `PhaseChanged(SETTLING)`。
7. `tick = t + 1`。`Frame.tick = t + 1`，`Frame.prices = P(t+1)`，`Frame.events` 依上述產生順序排列。

`room` 的責任是把「牆上時間」變成「第幾個 tick 的輸入」：每個 tick 的排程時刻一到，收走輸入佇列、呼叫一次 `Step`、把結果編碼一次後廣播。`sim` 不知道時間存在。

房間只有一條時間軸：WAITING 的截止時刻（房間開始後 5 秒）、COUNTDOWN 的截止時刻（進入倒數後 3 秒），以及開局後 tick `t` 的排程時刻 `t0 + t × 50 ms`（`t0` 是實際開局的時刻）。房間把下一次喚醒設在這條時間軸的下一個時刻，不另設固定節拍；每次醒來，把已到期的事依序做完——開局後就是把排程時刻已到的 tick 依序跑完，一次最多 10 個，剩下的下一輪立刻接著補，中間讓輸入有機會進來。不數喚醒次數：房間忙時喚醒會被延後或丟掉，數次數的話一局在牆上時間會被拉長、用戶端估的伺服器時鐘被迫跳動；喚醒與排程各有起點的話，整局每個 tick 會固定晚一截（lessons L-012）。

## 3. 伺服器輸出節奏

| 訊息 | 時機 |
|---|---|
| `Welcome` + `Snapshot` | 每條連線通過 `Hello` 後（含重連） |
| `Frame` | 每 tick 一則，全房共用同一份已編碼位元組 |
| `Snapshot` | `tick mod 20 == 0` 時，緊接在該 tick 的 `Frame` 之後，全房共用 |
| `RoundResult` | tick 1800 的 `Frame` 之後；接著以 1000 關線 |
| `FireRejected` | 只送給開火者，在該 tick 的 `Frame` 之前 |

**幀序**（用戶端照這個順序處理）：

1. 連線通過 `Hello` 後先收 `Welcome`，再收 `Snapshot`（當下狀態）。用戶端以這個快照整個取代鏡像。
2. 開局前（WAITING、COUNTDOWN）sim tick 固定為 0。階段切換以 `Frame{tick = 0, events = [PhaseChanged(COUNTDOWN)]}` 廣播；倒數 60 tick（3 秒）後送 `Frame{tick = 0, events = [PhaseChanged(PLAYING)]}`，緊接 `Snapshot{tick = 0}`。
3. 之後每 50 ms 一則 `Frame{tick = t}`，內容是 sim 從 `t − 1` 推進到 `t` 的事件（所以 `BulletFired.fire_tick = t − 1`）；`t` 為 20 的倍數時 `Frame` 後緊接 `Snapshot`。
4. `PlayerPresence` 不屬於模擬狀態（不進雜湊）：有人連上或斷線時附加在當 tick `Frame.events` 的最後面；開局前用 `Frame{tick = 0}` 單獨送。
5. tick 1800 的 `Frame` 之後送 `RoundResult`，再以 1000 關線。

## 4. 時鐘同步

目標：用戶端能回答「現在伺服器是第幾個 tick（含小數）」。

```text
Ping{t0}  →  Pong{t0, S, e}，於本地時間 t1 收到        // t 皆為 performance.now()，單調
rtt    = t1 - t0
server = S * 50 + e                                     // 伺服器回覆當下的毫秒
sample = server + rtt / 2 - t1                          // 伺服器時鐘 − 本地時鐘
```

- 保留最近 9 筆樣本；丟棄 `rtt > 中位數 rtt × 1.5 + 10 ms` 的離群值；估計值取其餘樣本 `sample` 的**中位數**。
- 套用值向估計值**平滑靠攏**：每個畫面最多調 0.5 ms。差距超過 100 ms 時直接跳到估計值並計數（`clock_snap_total`）。
- 節奏：連上時、收到 `PhaseChanged(PLAYING)` 時、重連後，各連續 5 次、間隔 150 ms；之後每 2 秒一次。
- 開局前（WAITING、COUNTDOWN）伺服器 tick 固定 0，`Pong` 回 `server_tick = 0`、`tick_elapsed_ms = 0`，這些樣本沒有意義：鏡像階段還不是 PLAYING／BOSS 時**丟棄**時鐘樣本，進入 PLAYING 時清空樣本並重新連發。結算後（SETTLING）同樣丟棄。
- 防呆：若收到的 `Frame.tick` 比估計的伺服器 tick 還新 0.5 tick 以上，代表偏移估低了，立即補上差額。

`estServerTick(now) = (now + offset) / 50`。

## 5. 渲染時間軸

```text
renderTick = estServerTick(now) - D
D = clamp( ceil((rtt / 2 + jitterP95) / 50) + 1, 2, 6 )       // 單位 tick；每 2 秒最多變動 1，變動時以 500 ms 平滑過渡
```

- **目標**：`pos(renderTick - spawn_tick)`，以路徑公式取小數 tick（顯示層用浮點即可）。不需要插值緩衝，因為路徑本身是連續函式。
- **別人的子彈**：`pos(renderTick - fire_tick)`，同樣是公式。
- **事件的顯示時機**：狀態層收到事件就更新權威鏡像，但實體保留 `despawnTick`；顯示層只畫 `spawn_tick ≤ renderTick < despawnTick` 的實體，並在 `renderTick` 越過事件 tick 時才觸發特效與數字跳動。HUD 與名牌上的籌碼、庫存、分數也一樣：讀畫面時刻（`renderTick`）的值，派彩、到期退還、別人的開火扣款等畫面演到才算進去；派彩演到的時刻是金幣飛到名牌的時刻（[art-direction](../art-direction.md) §6.1，最晚 tick 1800），不是擊殺的那一刻；只有自己的開火按下就扣（§6）。還在飛的派彩與還沒演到的退還已經進帳、可以花，花掉之後畫面上的錢會不夠扣：這時顯示 0，等金幣到了補滿花掉的再往上加，不顯示負數。HUD 的籌碼、分數裡的籌碼、名牌是同一個值，下限只夾一次；能不能開火看 `spendableChips`，不看這個值。
- 視窗切到背景再回來：`renderTick` 會自然跳到現在，中間的特效全部丟棄，不補播。

## 6. 本地預測與回滾（只限自己的子彈）

按下開火的當下：

1. 以本地狀態預檢（冷卻、籌碼、角度）。不通過就不送。只有「冷卻未到」是暫時的：這一下先記住（最多一發），冷卻一到再從第 1 步重來；按住期間也是每次冷卻一到就重來一次。其他原因不通過就停，不重試（操作手感見 [art-direction §8](../art-direction.md)）。
2. 送出 `Fire{client_seq, angle, bet}`；砲口火光與後座力立即播放。
3. 建立**預測子彈**，並把能花的籌碼扣掉押注：`spendableChips = 權威籌碼 − Σ未確認預測子彈的押注`（本地預檢看它）。HUD 與名牌上自己的籌碼是畫面時刻的值（§5）再扣同一筆未確認押注、最少 0，分數用的也是它，所以按下當下就少。

**時間扭曲收斂**。權威子彈在渲染時間軸上會晚 `L ≈ rtt/2 + (0~50 ms) + D × 50 ms` 才出膛（典型 150–250 ms）。預測子彈不等它：

```text
視覺年齡 a_v(τ)：τ 為按下後經過的毫秒，Tc = 400 ms
τ <  Tc：a_v = τ × (Tc − L) / Tc / 50          // 立即出膛，以略慢的速度飛
τ ≥ Tc：a_v = (τ − L) / 50                     // 與權威時間軸重合
```

收到 `BulletFired{seat = 我, client_seq}` 時，把預測子彈綁定到 `bullet_id` 與真正的 `fire_tick`，以實際值重算 `L`（若尚在收斂期就平滑接上）。此後它就是一顆普通子彈。

**回滾**

| 情況 | 處理 |
|---|---|
| 收到 `FireRejected{client_seq}` | 移除該預測子彈（播熄火特效）、`spendableChips` 加回押注；依原因修正本地冷卻或籌碼認知 |
| 1 秒內沒有 ack 也沒有 reject | 視同被拒並回滾；連線標記為可疑，若連續發生則主動重連（已經在重連、或重連的快照還沒到時不觸發） |
| 重連後 | 以快照的 `last_client_seq` 判斷哪些已處理：已處理的看快照裡有沒有對應子彈；未處理的全部回滾。下一個 `client_seq` 取 `max(本地下一號, last_client_seq + 1)`：快照的值只用來往上調，不得把本地序號倒回去（還在路上的開火可能尚未計入快照，重用序號會被判為過期，lessons L-003） |

不預測的東西：命中、擊殺、派彩、庫存、行情。這些只在事件到達且 `renderTick` 越過後才顯示。

## 7. 狀態雜湊

用途：每秒一次的去同步偵測（用戶端 vs 伺服器）、黃金重播、L4 四個瀏覽器互相比對。

雜湊只涵蓋**公開的模擬狀態**；整個模擬狀態裡沒有隱藏欄位（翻新貨真假是 PRF 的輸出，不是狀態），所以公開雜湊不洩漏任何資訊。

**進雜湊的條件：每個用戶端都能只從公開訊息（Snapshot 與 Frame）推導出這個值。** 只經私下訊息改變的欄位不進雜湊，否則其他人的鏡像一定去同步。`last_client_seq` 就是這種欄位：被拒的開火也會推進它（§2 第 1 步），但 `FireRejected` 只送給開火者。它仍留在 Snapshot 的 `PlayerState` 裡，供開火者重連後對齊序號。（2026-12-05 由 MRH1 改為 MRH2：MRH1 含 `last_client_seq`，L4 實測一人被拒、同房其他頁去同步；lessons L-004。遊戲結果不變，`rules_version` 不動，黃金重播當時尚未產生。）

演算法：FNV-1a 64 位元（offset basis `0xcbf29ce484222325`，prime `0x100000001b3`），輸入為下列位元組串，所有整數**小端**：

```text
"MRH2"                                    4 bytes ASCII
u32  tick
u8   phase                                RoomPhase 數值
座位 0..3 各一筆：
  u64 chips, u64 wagered, u64 paid_out
  u32 inventory_units[5]
  u32 next_fire_tick
  u8  flags                               bit0 = is_bot
u32  目標數；依 id 遞增：u32 id, u8 kind, u16 path_id, u32 spawn_tick
u32  子彈數；依 id 遞增：u32 id, u8 seat, u8 bet, u16 angle, u32 fire_tick, u32 client_seq
u32  prices[5]
u32  next_target_id, u32 next_bullet_id
```

- 連線狀態（`connected`）與顯示名稱不屬於模擬狀態，不進雜湊。
- Go 實作在 `games/memory-rush/internal/sim`；TypeScript 實作在 `games/memory-rush/web/src/state/hash.ts`（把 64 位元拆成高低兩個 32 位元半部做乘法，結果與 `BigInt` 版逐位元相同，由性質測試對照；測試建置每 tick 算一次供 `hashAt` 查詢）。
- 兩個實作共用同一組測試向量 `games/memory-rush/shared/testdata/hash_vectors.json`（L1 與前端單元測試都跑）。

## 8. 快照與去同步

用戶端在套用完 tick `T` 的 `Frame` 後收到 `Snapshot{tick = T}`：

1. 對自己的鏡像狀態算雜湊，與 `state_hash` 比對。
2. 相同 → 丟棄快照內容（或在開發模式下做欄位級比對）。
3. 不同 → `desync_total += 1`、記錄雙方雜湊與 tick、**以快照整個取代鏡像狀態**；未確認的預測子彈：`client_seq ≤ last_client_seq` 的照 §6「重連後」處理（看快照裡有沒有對應子彈），其餘保留（連線還在，它們可能仍在路上），序號同樣只往上調。特效不補播。

正式環境下去同步應該是 0；L3、L4、L5 都把「去同步次數 = 0」當成通過條件。

## 9. 斷線、重連與慢用戶端

| 情境 | 行為 |
|---|---|
| 用戶端 1 秒沒收到任何 `Frame` | 判定斷線，關閉 socket，開始重連 |
| 重連 | 退避 250 ms、500 ms、1 s、2 s（各加 ±20% 抖動），同一局最多 5 次；沿用同一張 `room_token` |
| 重連成功 | 收到 `Welcome` + `Snapshot`，整個取代狀態；時鐘同步重新起跳（連續 5 次 `Ping`） |
| 斷線期間 | 座位保留、砲台不動；飛行中的子彈照常結算 |
| 慢用戶端 | 每條連線的寫佇列容量 64 則（約 3 秒的幀）。佇列滿 → 伺服器送 `Error{SLOW_CONSUMER}` 並以 4008 關線；用戶端立即重連，以快照追上 |
| 寫入逾時 | 單次寫入期限 2 秒，逾時同上處理 |
| 伺服器關機 | 停止配對，進行中的房間打完才關（[docs/backend.md](../../../../docs/backend.md) §8） |

「踢掉重連」而不是「丟幀」的理由：事件幀不可丟（丟了狀態就錯），與其為落後的連線維護補送邏輯，不如讓它用快照一次追上——重連路徑本來就必須存在且必須正確。

## 10. 輸入驗證與防作弊

| 威脅 | 對策 |
|---|---|
| 竄改用戶端加快射速、改押注、亂射角度 | 伺服器逐項驗證並以伺服器 tick 計冷卻；`client_tick` 不採信 |
| 自稱命中 | 協定裡沒有「我打中了」這種訊息 |
| 透視翻新貨真假、預知行情 | 這些資訊在揭露前不存在於任何下行訊息或雜湊中 |
| 由行情輸出反推亂數狀態 | 使用 SHA-256 PRF（game-rules §6） |
| 重放、亂序 | `client_seq` 必須嚴格遞增；`room_token` 綁定玩家、房間、座位且短效 |
| 洪水攻擊 | 每連線訊息速率限制、訊息大小限制；每來源（IPv4 位址、IPv6 /64）的登入速率限制與同時連線上限，還沒送 `Hello` 的連線有全站與區塊上限（[protocol.md](protocol.md) §5） |
| 伺服器事後改結果 | 開局承諾 `sha256(seed)`、局終揭露、可重播驗證 |
| 多開互相餵分 | 不在 v1 範圍（純積分、無獎勵） |

## 11. 重播

`ReplayLog`（[`replay.proto`](../../../../proto/memoryrush/v1/replay.proto)）記錄：種子、版本、每個有輸入的 tick 的**已排序**開火輸入（含被拒絕的，因為拒絕也會推進 `last_client_seq`）、每 20 tick 的狀態雜湊、最終雜湊。

`replay(log)`：以 `seed` 建立 `sim`，逐 tick 餵入對應輸入，在每個檢查點比對雜湊。任何一處不符即回報第一個不符的 tick。
同一支函式用在三個地方：L2 黃金回歸、`games/memory-rush/cmd/replay verify`（稽核）、驗牌二級（編成 WebAssembly）。

## 12. 測試鉤子

前端在測試建置（`VITE_TEST_HOOK=1`）下掛出 `window.__MR_TEST__`，讓 Playwright 讀狀態而不必解析畫面：

| 成員 | 回傳 |
|---|---|
| `tick()` | 鏡像狀態的 tick |
| `stateHash()` | 當前鏡像狀態的雜湊（16 位十六進位字串） |
| `hashAt(tick)` | 該 tick 套用完 `Frame` 後的雜湊（保留最近 200 tick） |
| `publicState()` | 鏡像狀態的 JSON（玩家、目標、子彈、行情） |
| `desyncCount()` | 去同步次數 |
| `clock()` | `{ offsetMs, rttMs, renderDelayTicks }` |
| `fire(angle, bet)` | 以程式觸發一次開火（走與 UI 相同的路徑）；回傳 `client_seq`，本地預檢不通過回傳 `−RejectReason`，沒有連線回傳 0 |
| `result()` | 收到的 `RoundResult`（JSON，`seed` 為十六進位字串），未結算為 `null` |
| `roomId()`、`seat()` | 房間 id（用來查 `/debug/hash`）、自己的座位 |
| `phase()`、`renderTick()` | 鏡像階段、目前的渲染時間軸（小數 tick） |
| `spendableChips()` | 能花的籌碼（權威籌碼 − 未確認押注，§6）；HUD 顯示的是畫面時刻的值，不是這個 |
| `predictions()` | 最近 32 發的預測結果 `{clientSeq, bet, status, bulletId, reason, pressedAt}`，`status` 為 `pending`／`bound`／`rejected`／`timeout`／`dropped`，`pressedAt` 是這一發在頁面時鐘上開出的時刻（ms） |
| `fireUnchecked(angle, bet)` | 跳過本地預檢直接送出（只給測試觸發伺服器拒絕用） |
| `reconnectCount()`、`resumeCount()`、`connStatus()`、`dropConnection()` | 排過幾次重連（含沒接上的那幾次）、成功接回幾次（重連後收到第一份快照才算）、連線狀態；主動斷線並走重連流程 |
| `checkpoints()` | 整局每個快照點的帳 `{points: [{tick, local, server}], gaps: [{from, to}]}`：本機在快照到達時自己算出的雜湊（整個載入的那一份是 `null`）、快照帶來的伺服器雜湊；斷線區間從斷線時鏡像的 tick 到補上的那份快照的 tick（lessons L-902） |
| `triggerIdle()` | 扳機靜下來了：沒有按著，也沒有記住要補開的那一發 |
| `plateRects()` | 各座位名牌在螢幕上的外框 `[{seat, x, y, w, h}]`（CSS px）：畫布內容 uicheck 量不到，回大廳膠囊的讓位靠它檢查 |
| `aimRange()`、`aimAngle()` | 自己座位的合法角度範圍 `[lo, hi]`；目前的瞄準角度 |
| `verify()` | 最近一次「我要驗牌」的結果 `[{key, ok, summary}]` |
| `errorCount()`、`poolGrowTotal()` | 錯誤回報計數、物件池成長次數 |
| `demoFx(what, kind, seat?)` | `?gallery=1` 上播一次演出，走和對局相同的路徑：`what` 是 `hit`／`kill`／`fake`／`warning`（從現在起播一段 Boss 警告），`kind` 是目標種類 1..5，`seat` 是擊殺者（預設自己；別人的大獎只演座位區提示） |
| `fxStats()` | 演出現在的狀態 `{particles, coins, floaters, badges, dim, warning, bossShow, shaking}`：粒子、金幣、浮動文字、座位提示各幾個，壓暗多深，警告條、滿版、震動有沒有在播 |
| `fxProbe(plan)` | 閃光量測（art-direction §8）：在 `?gallery=1` 停下畫面時鐘，以 `plan.stepMs` 逐幀播 `plan.frames` 幀、照 `plan.events` 在指定幀叫 `demoFx`，回傳 `plan.regions`（`q0`..`q3` 場地四等分、`t1`..`t5` 目標本體外框）每幀的平均相對亮度 |
| `useLowRes()` | 換成 `@0.5x` 圖集（和低階裝置判定後一樣） |

伺服器在測試模式（`MR_TEST_MODE=1`）另提供 `GET /debug/hash?room=<room_id>&tick=<t>`：回 16 位十六進位字串，保留最近 200 tick，沒有就 404。
`?gallery=1` 也只在測試建置存在：靜態排出所有素材，供截圖比對。

正式建置不得包含此鉤子：L0 以「在 `dist/` 搜尋 `__MR_TEST__` 必須為零筆」把關。

## 13. 參數表

| 參數 | 值 | 位置 |
|---|---|---|
| tick 頻率 | 20 Hz | 規則 |
| 快照間隔 | 20 tick | 伺服器 |
| 時鐘樣本數／平滑上限／跳變門檻 | 9／0.5 ms 每畫面／100 ms | 用戶端 |
| 渲染延遲 D | 2–6 tick，自適應 | 用戶端 |
| 預測收斂時間 Tc | 400 ms | 用戶端 |
| ack 逾時 | 1 秒 | 用戶端 |
| 斷線判定 | 1 秒無 `Frame` | 用戶端 |
| 一次喚醒最多補跑的 tick | 10 個（500 ms 的遊戲時間） | 伺服器 |
| 寫佇列容量／寫入期限 | 64 則／2 秒 | 伺服器 |
| 輸入佇列容量（每房） | 256 則 | 伺服器 |
| 閒置逾時 | 15 秒 | 伺服器 |

用戶端參數是手感調校的起點，依實測調整後把最終值寫回本表。2026-12-05 無人值守開發期間沒有真人試玩，用戶端參數維持起點值；L4 的 `fire-predict`、`reject-rollback`、`reconnect` 情境在本機（近乎零延遲）通過。加延遲與實機的調校列在 [roadmap.md](../roadmap.md)「之後」。
