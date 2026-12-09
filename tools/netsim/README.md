# @arcade/netsim：四種網路條件的共用測試套件

各款遊戲的 Playwright（L4）用它在四種網路條件下跑同一組測試（憲法與 07 驗收條件 A4、B9–B11、C6；`docs/acceptance/A4.md`）。
它把頁面的 WebSocket 與一般請求攔下來，照條件延後再送，另外提供斷網、切斷，以及在頁面內每個畫面取樣、算凍結與恢復時間的工具。

| 條件 | 名稱       | 往返加多少 | 抖動  | 掉包 |
| ---- | ---------- | ---------- | ----- | ---- |
| 基準 | `baseline` | 0          | 0     | 0    |
| 輕度 | `light`    | 80 ms      | 0     | 0.5% |
| 中等 | `medium`   | 150 ms     | 30 ms | 2%   |
| 惡劣 | `severe`   | 300 ms     | 80 ms | 3%   |

數值只定義在 `src/profiles.ts`，測試與遊戲一律引用 `PROFILES`。

## 用法

```ts
import {
  Netsim,
  PROFILES,
  startSampler,
  stopSampler,
  countStalls,
  perMinute,
} from '@arcade/netsim';

test('中等網路：不誤判重連', async ({ browser }) => {
  const context = await browser.newContext();
  // 一位玩家一個情境；要在頁面開 WebSocket 之前掛上
  const net = await Netsim.attach(context, { profile: 'medium' });
  // 種子在開跑前記下：測試逾時就跑不到最後，那時才記會查不到
  test.info().annotations.push({ type: 'netsim', description: `seed=${net.seed}` });
  const page = await context.newPage();
  await page.goto('/');
  // probe 在頁面裡執行，只能用頁面裡的東西（不能引用測試檔的變數）
  await startSampler(page, () => ({ render: window.__MR_TEST__?.renderTick() ?? -1 }));
  // …玩一段…
  const { samples } = await stopSampler(page);
  const freezes = countStalls(samples, 'render', 100);
});
```

在遊戲的 `web/package.json` 加 `"@arcade/netsim": "workspace:*"`（devDependencies）後 `pnpm install`。

| API                                                                  | 做什麼                                                                                                                     |
| -------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `Netsim.attach(page 或 context, { profile, seed, http })`            | 掛上攔截。`http: false` 只延後 WebSocket。`seed` 不給就隨機，用過的在 `net.seed`，失敗時印出來才能重現                     |
| `net.setProfile(條件)`                                               | 中途換條件，下一則訊息起生效                                                                                               |
| `net.startOutage()`／`net.endOutage()`／`net.outage(ms)`             | 斷網：進行中的連線停住（不關線），新連線停在「連線中」，一般請求停住；恢復後扣住的訊息依序送出。`endOutage()` 回傳恢復時刻 |
| `net.cut(code = 1006)`                                               | 切斷所有進行中的 WebSocket：頁面收到異常關閉，伺服器那端也關掉                                                             |
| `net.stats`                                                          | 開了幾條連線、上下行幾則、幾則因掉包重傳、切斷幾次                                                                         |
| `maxOneWayMs(條件)`                                                  | 條件不變時，一則訊息單程最多等多久（含重傳）。自訂條件可以設 `maxRetries`（0 到 8，預設 8）限制最多重傳幾次（見「模型」）  |
| `startSampler(page, probe)`／`mark(page, 名稱)`／`stopSampler(page)` | 頁面內每個畫面（requestAnimationFrame）記一筆 `{ t: Date.now(), ...probe() }`                                              |
| `countStalls(樣本, 欄位, 門檻 ms, 進行中?)`                          | 值超過門檻沒前進的次數（畫面凍結）                                                                                         |
| `countJumps(樣本, 欄位, 門檻)`                                       | 相鄰兩筆差超過門檻的次數（時鐘跳變）                                                                                       |
| `recoveryMs(樣本, 欄位, 時刻)`                                       | 從某時刻起，值第一次前進要多久（恢復時間）                                                                                 |
| `percentile`、`perMinute`                                            | 百分位數（最近秩法）、換算每分鐘次數                                                                                       |

各款遊戲的門檻（誤判重連、去同步、輸入不遺失、凍結、可見修正、恢復時間）寫在該款的 `RULES.md` 與它自己的 L4 測試；這個套件只提供條件與量測，不判斷遊戲合不合格。

## 模型

- **延遲**：條件的延遲加在往返上，上下行各一半。ui-kit 的連線面板規格也是這個意思（`platform/web/ui-kit/design/screens-and-states.md` §3：注入 150 ms 時，面板的延遲落在 150 ms 加基準延遲）。
- **抖動**：每則訊息的單程延遲 = 延遲/2 ± 抖動/2，均勻分布；沒掉包時往返落在 延遲 ± 抖動。
- **保序**：WebSocket 跑在 TCP 上，同一個方向後送的訊息不會比先送的早到。抖動大於送出間隔時，後一則會被前一則擋住，平均延遲因此略高於設定值（惡劣條件、每 50 ms 一則時約多 4 ms），這是 TCP 本來的行為。
- **掉包**：TCP 會重傳，所以掉包不會讓訊息消失，而是讓它（和排在後面的）晚到。每則訊息、每個方向以掉包率判定；掉一次多等一個重傳逾時 `max(200 ms, 延遲 + 2 × 抖動)`，連續掉包時逾時加倍。依據：RFC 6298 §2 的 RTO = SRTT + 4·RTTVAR（往返均勻分布在 延遲 ± 抖動 時 RTTVAR ≈ 抖動/2），§5.5 的指數退避，下限取 Linux 的 200 ms（`TCP_RTO_MIN`）。現代 Linux 有 RACK-TLP，在連續送訊息時通常比逾時更早補送，所以這個換算偏保守（偏難），屬於推論。
- **最多等多久**：一則訊息最多連續重傳 8 次，再掉就當作送到；自訂條件可以用 `maxRetries` 設得更少。條件不變時，一則訊息單程最多等 `maxOneWayMs(條件)` = 延遲/2 + 抖動/2 + 重傳逾時 × (2^最多重傳次數 − 1)，被前一則擋住也不會超過。標準條件的上限是 51 到 117 秒，但機率極小（3% 掉包連掉 8 次約 6.6e-13）；掉包率高的自訂條件會真的碰到：50% 掉包、不設上限時，8 次往返的測試約 8% 的種子要等超過 60 秒（L-1002）。
- **建立連線**：TCP 握手與 WebSocket 升級各一個往返，期間頁面上的 WebSocket 停在「連線中」。
- **一般請求**：一次請求加回應算一個往返（假設連線重用），整段延遲放在送出前，由瀏覽器自己送出（cookie、來源標頭照常）。掛上一般請求的攔截會關掉 HTTP 快取（Playwright 的 `route` 本來就這樣），量到的是沒有快取的載入。
- **斷網**：模擬訊號消失。進行中的連線停住但不關（像 TCP 等重傳），新連線停在「連線中」直到恢復；遊戲自己的看門狗會判定斷線並重連。要模擬「連線被切斷」用 `cut()`。

## 查證：為什麼不用 Chromium 的網路模擬

2026-12-09 在本機實測（Playwright 1.65.2 內附的 Chromium 159.0.8154.6），同一個 WebSocket 回音伺服器、各量 20–40 次往返：

| 做法                                                      | 一般請求 | WebSocket 往返中位數   | 結論                          |
| --------------------------------------------------------- | -------- | ---------------------- | ----------------------------- |
| 不模擬                                                    | 0 ms     | 0 ms                   | 對照                          |
| CDP `Network.emulateNetworkConditions`，latency 150       | 151 ms   | 0 ms                   | **對 WebSocket 沒有作用**     |
| 同上，`packetLoss: 50`（參數被接受）                      | —        | 0 ms、0 則遺失         | **掉包對 WebSocket 沒有作用** |
| CDP `Network.emulateNetworkConditionsByRule`，latency 150 | —        | 0 ms                   | 同樣沒有作用                  |
| CDP 離線（`offline: true`），連線建立後才切               | —        | 不關線，但訊息不再往返 | 只能做「斷網」，做不了延遲    |
| Playwright `routeWebSocket`，單程延後 0 ms                | —        | 4 ms                   | 轉送本身的開銷約 3–5 ms       |
| Playwright `routeWebSocket`，單程延後 75 ms               | —        | 155 ms（153–166）      | 準確                          |
| 本機 TCP 代理，單程延後 75 ms                             | 154 ms   | 154 ms                 | 準確，但要另起程序、管埠號    |

另外實測：`routeWebSocket` 的處理函式延後才呼叫 `connectToServer()` 時，頁面上的 WebSocket 一直停在「連線中」（用來做斷網時的新連線）；路由端 `close({ code: 1006 })` 時頁面收到 1006；代連時來源（Origin）、Cookie、User-Agent 標頭照原樣轉給伺服器。

選 `routeWebSocket`（加上一般請求的 `route`）的理由：Playwright 官方 API（1.48 起，頁面與瀏覽器情境都有；[WebSocketRoute](https://playwright.dev/docs/api/class-websocketroute)），不另起程序、不加依賴、每位玩家可以各自一種網路，三款遊戲不管用 WebSocket 還是一般請求都適用。代價是 Playwright 轉送本身多 3–5 ms，已算進自測的容許範圍。

實測腳本與原始輸出放在交接筆記（PR 說明的「證據」）；結論請協調線登記到 `docs/references.md`。

## 自測

- `src/*.test.ts`（L1，`make l1-tool-netsim`）：四種條件的往返延遲、抖動範圍、掉包率、保序、重傳逾時與指數退避（固定種子清單加一個隨機種子，失敗時印出種子）；傳送管的斷網與恢復（假時鐘）；量測函式。
- `e2e/netsim.spec.ts`（L4，`make l4-tool-netsim`）：在真的 Chromium 裡量頁面看到的 WebSocket 往返與一般請求延遲（四種條件）、高掉包時的重傳延遲與最多重傳次數、斷網（訊息扣住、新連線停在連線中、請求停住、恢復後依序送達）、切斷（1006）、頁面主動關線的順序、中途換條件。不起伺服器：頁面與回音伺服器都在測試行程內假造。

本機負載很高時（例如很多 session 同時跑），計時會有幾十毫秒的雜訊；自測的容許範圍取「分得出條件、不被雜訊打紅」的寬度，精確的數字由 L1 的性質測試把關。

測試的時間要算得出上限，不靠運氣：自測的每個測試開頁面時都宣告會經過幾次排程（一則訊息的一個方向算一次），開跑前先算「排程次數 × `maxOneWayMs`」，超過測試時間上限的一半就直接失敗並說明，不等到逾時；有掉包的條件因此都設了 `maxRetries`。種子也在開跑前記成測試註記。遊戲的測試要確定時間上限時照同樣的算法。
