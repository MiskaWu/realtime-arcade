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
   不論接受與否，`last_client_seq` 都前進到該值。
2. **生成**：`spawn_tick == t` 的目標進場，順序為（波次遞增、成員遞增），最後才是 Boss；事件 `Spawned`。
3. **移動與命中**：子彈依 `bullet_id` 遞增逐顆處理——對「此刻仍存活」的目標做 `[t, t+1]` 區間的掃掠，取最早命中者，**立刻**擲骰結算（事件 `Hit`）。
   先處理的子彈若擊殺目標，後處理的子彈就打不到它，會繼續飛。
4. **到期**：年齡達 160 tick 的子彈退還押注（事件 `BulletExpired`）；年齡達路徑時長的目標靜默移除。
5. **行情**：算出 `P(t+1)`；若有事件在 `t+1` 開始，發 `MarketNews`。
6. **階段**：`t+1 == 1200` 發 `PhaseChanged(BOSS)`；`t+1 == 1800` 退還所有飛行中子彈（各發 `BulletExpired`）、算分、發 `PhaseChanged(SETTLING)`。
7. `tick = t + 1`。`Frame.tick = t + 1`，`Frame.prices = P(t+1)`，`Frame.events` 依上述產生順序排列。

`room` 的責任是把「牆上時間」變成「第幾個 tick 的輸入」：每 50 ms 收走輸入佇列、呼叫一次 `Step`、把結果編碼一次後廣播。`sim` 不知道時間存在。

## 3. 伺服器輸出節奏

| 訊息 | 時機 |
|---|---|
| `Welcome` + `Snapshot` | 每條連線通過 `Hello` 後（含重連） |
| `Frame` | 每 tick 一則，全房共用同一份已編碼位元組 |
| `Snapshot` | `tick mod 20 == 0` 時，緊接在該 tick 的 `Frame` 之後，全房共用 |
| `RoundResult` | tick 1800 的 `Frame` 之後 |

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
- 節奏：開局前連續 5 次、間隔 150 ms；之後每 2 秒一次。
- 防呆：若收到的 `Frame.tick` 比估計的伺服器 tick 還新 0.5 tick 以上，代表偏移估低了，立即補上差額。

`estServerTick(now) = (now + offset) / 50`。

## 5. 渲染時間軸

```text
renderTick = estServerTick(now) - D
D = clamp( ceil((rtt / 2 + jitterP95) / 50) + 1, 2, 6 )       // 單位 tick；每 2 秒最多變動 1，變動時以 500 ms 平滑過渡
```

- **目標**：`pos(renderTick - spawn_tick)`，以路徑公式取小數 tick（顯示層用浮點即可）。不需要插值緩衝，因為路徑本身是連續函式。
- **別人的子彈**：`pos(renderTick - fire_tick)`，同樣是公式。
- **事件的顯示時機**：狀態層收到事件就更新權威鏡像，但實體保留 `despawnTick`；顯示層只畫 `spawn_tick ≤ renderTick < despawnTick` 的實體，並在 `renderTick` 越過事件 tick 時才觸發特效與數字跳動。
- 視窗切到背景再回來：`renderTick` 會自然跳到現在，中間的特效全部丟棄，不補播。

## 6. 本地預測與回滾（只限自己的子彈）

按下開火的當下：

1. 以本地狀態預檢（冷卻、籌碼、角度）。不通過就不送。
2. 送出 `Fire{client_seq, angle, bet}`；砲口火光與後座力立即播放。
3. 建立**預測子彈**，並把顯示用籌碼扣掉押注：`displayChips = 權威籌碼 − Σ未確認預測子彈的押注`。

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
| 收到 `FireRejected{client_seq}` | 移除該預測子彈（播熄火特效）、`displayChips` 加回押注；依原因修正本地冷卻或籌碼認知 |
| 1 秒內沒有 ack 也沒有 reject | 視同被拒並回滾；連線標記為可疑，若連續發生則主動重連 |
| 重連後 | 以快照的 `last_client_seq` 判斷哪些已處理：已處理的看快照裡有沒有對應子彈；未處理的全部回滾。`client_seq` 從 `last_client_seq + 1` 接續 |

不預測的東西：命中、擊殺、派彩、庫存、行情。這些只在事件到達且 `renderTick` 越過後才顯示。

## 7. 狀態雜湊

用途：每秒一次的去同步偵測（用戶端 vs 伺服器）、黃金重播、L4 四個瀏覽器互相比對。

雜湊只涵蓋**公開的模擬狀態**；整個模擬狀態裡沒有隱藏欄位（翻新貨真假是 PRF 的輸出，不是狀態），所以公開雜湊不洩漏任何資訊。

演算法：FNV-1a 64 位元（offset basis `0xcbf29ce484222325`，prime `0x100000001b3`），輸入為下列位元組串，所有整數**小端**：

```text
"MRH1"                                    4 bytes ASCII
u32  tick
u8   phase                                RoomPhase 數值
座位 0..3 各一筆：
  u64 chips, u64 wagered, u64 paid_out
  u32 inventory_units[5]
  u32 last_client_seq, u32 next_fire_tick
  u8  flags                               bit0 = is_bot
u32  目標數；依 id 遞增：u32 id, u8 kind, u16 path_id, u32 spawn_tick
u32  子彈數；依 id 遞增：u32 id, u8 seat, u8 bet, u16 angle, u32 fire_tick, u32 client_seq
u32  prices[5]
u32  next_target_id, u32 next_bullet_id
```

- 連線狀態（`connected`）與顯示名稱不屬於模擬狀態，不進雜湊。
- Go 實作在 `internal/sim`；TypeScript 實作在 `web/src/state/hash.ts`（以 `BigInt` 計算，每秒一次、約 1–2 KB 輸入，成本可忽略）。
- 兩個實作共用同一組測試向量 `shared/testdata/hash_vectors.json`（L1 與前端單元測試都跑）。

## 8. 快照與去同步

用戶端在套用完 tick `T` 的 `Frame` 後收到 `Snapshot{tick = T}`：

1. 對自己的鏡像狀態算雜湊，與 `state_hash` 比對。
2. 相同 → 丟棄快照內容（或在開發模式下做欄位級比對）。
3. 不同 → `desync_total += 1`、記錄雙方雜湊與 tick、**以快照整個取代鏡像狀態**；未確認的預測子彈依 §6「重連後」的規則處理。特效不補播。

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
| 伺服器關機 | 停止配對，進行中的房間打完才關（[../backend.md](../backend.md) §8） |

「踢掉重連」而不是「丟幀」的理由：事件幀不可丟（丟了狀態就錯），與其為落後的連線維護補送邏輯，不如讓它用快照一次追上——重連路徑本來就必須存在且必須正確。

## 10. 輸入驗證與防作弊

| 威脅 | 對策 |
|---|---|
| 竄改用戶端加快射速、改押注、亂射角度 | 伺服器逐項驗證並以伺服器 tick 計冷卻；`client_tick` 不採信 |
| 自稱命中 | 協定裡沒有「我打中了」這種訊息 |
| 透視翻新貨真假、預知行情 | 這些資訊在揭露前不存在於任何下行訊息或雜湊中 |
| 由行情輸出反推亂數狀態 | 使用 SHA-256 PRF（game-rules §6） |
| 重放、亂序 | `client_seq` 必須嚴格遞增；`room_token` 綁定玩家、房間、座位且短效 |
| 洪水攻擊 | 每連線訊息速率限制、訊息大小限制、每 IP 登入速率限制 |
| 伺服器事後改結果 | 開局承諾 `sha256(seed)`、局終揭露、可重播驗證 |
| 多開互相餵分 | 不在 v1 範圍（純積分、無獎勵） |

## 11. 重播

`ReplayLog`（[`replay.proto`](../../proto/memoryrush/v1/replay.proto)）記錄：種子、版本、每個有輸入的 tick 的**已排序**開火輸入（含被拒絕的，因為拒絕也會推進 `last_client_seq`）、每 20 tick 的狀態雜湊、最終雜湊。

`replay(log)`：以 `seed` 建立 `sim`，逐 tick 餵入對應輸入，在每個檢查點比對雜湊。任何一處不符即回報第一個不符的 tick。
同一支函式用在三個地方：L2 黃金回歸、`cmd/replay verify`（稽核）、驗牌二級（編成 WebAssembly）。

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
| `fire(angle, bet)` | 以程式觸發一次開火（走與 UI 相同的路徑） |
| `result()` | 收到的 `RoundResult`（JSON），未結算為 `null` |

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
| 寫佇列容量／寫入期限 | 64 則／2 秒 | 伺服器 |
| 輸入佇列容量（每房） | 256 則 | 伺服器 |
| 閒置逾時 | 15 秒 | 伺服器 |

用戶端參數是手感調校的起點，D3 之後依實測調整並把最終值寫回本表。
