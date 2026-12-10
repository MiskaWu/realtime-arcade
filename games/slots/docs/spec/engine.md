# 老虎機引擎規格：資料格式、結構驗證、機制策略

狀態：**待數學複核**（§5 的 `lines` 語意與 §7 的報告方法一併複核）。
第二款照 D-2026-12-09-S2-01 決定 5 降為純路數：§5.4（`ways`）與純路數版的第二款一起待數學複核（[titles/neon-quarry.md](titles/neon-quarry.md) §12）。
§5.5（`free-games`）與 §10 第 3 項隨免費遊戲版的第二款通過數學複核（[../math-review/neon-quarry-2026-12-09.md](../math-review/neon-quarry-2026-12-09.md)），延到交件後，目前沒有款式使用。
本檔讓第 2 項（引擎）與第 3 項（數學報告產生器）可以照著寫測試與實作；第二款只加資料與機制，不改引擎。
玩家規則、亂數與結算見 [game-rules.md](game-rules.md)；第一款的數值見 [titles/neon-orchard.md](titles/neon-orchard.md)。

## 1. 目標與邊界

- **一款老虎機 = 一份資料**：`games/slots/titles/<id>/` 底下的輪帶、賠付表、機制與 RTP 版本。
- **可替換的規則是策略**：判獎（線數、路數）與追加流程（免費遊戲）各是一個實作機制介面的套件，經註冊表依 id 取用。新增一種機制 = 加一個套件並註冊；引擎其他部分不動。
- **引擎內不得出現依款式名稱或款式 id 的分支**。款式之間的差異只能來自資料與機制參數。
- 數值與輪帶只寫在資料檔；程式與測試從資料讀，不抄數字（憲法第 5 條：規則數值只有一個來源）。規格裡的數字是設計稿與複核對象，資料檔建立後以資料檔為準（§3.6 的版本雜湊把兩者綁住）。

## 2. 套件切分

| 套件 | 內容 | 純度 |
|---|---|---|
| `games/slots/internal/sim` | 一局的計算：抽停點、組盤面、依序套用機制、彙總贏分。介面（§5）定義在這裡。 | 憲法第 2 條：零 I/O、零時鐘、零 goroutine、零浮點、零全域可變狀態；輸出只由（款式模型、版本、`K`、`nonce`）決定 |
| `games/slots/internal/mech/<機制>` | 每種機制一個套件，實作 §5 的介面（判獎與理論期望值）；目錄名是機制 id 去掉連字號（`lines`、`ways`、交件後的 `freegames`） | 同 sim；另允許 `math/big`（精確有理數，只用在 §5 的期望值計算） |
| `games/slots/internal/engine` | 讀資料檔、結構驗證（§4）、建立不可變的款式模型、算版本雜湊、載入時的 RTP 檢查（§8）、註冊表 | 有 I/O；不放判獎邏輯 |
| `games/slots/internal/mathreport` | 數學報告：理論 RTP、全窮舉、蒙地卡羅（§7） | 離線工具，不進伺服器的請求路徑 |
| `games/slots/titles/<id>/` | 款式資料（§3） | 資料 |

註冊表不是全域變數：伺服器與工具在 `main` 明確建立（例如 `engine.NewRegistry(lines.New(), …)`），再傳進載入器；測試可以只註冊需要的機制。
亂數的 PRF 用 `platform/fairness`（模組未就緒時用介面替身，標記待遷移）；拒絕取樣（[game-rules.md](game-rules.md) §4）在 sim 內，經一個可注入的抽樣介面，讓測試能強制走到重抽的分支。

## 3. 資料格式

設定檔用 YAML（專案的預設）。分數一律寫成字串 `"p/q"`，不經過浮點。YAML 解析套件在第 2 項查證後登記到 `docs/references.md`。

### 3.1 目錄

```text
games/slots/titles/<id>/
  title.yaml          款式定義：盤面、符號、押注、機制、版本清單
  paytable.yaml       賠付表
  lines.yaml          線（lines 機制的參數檔；其他機制有自己的參數檔或不需要）
  reels/<版本 id>.yaml  每個 RTP 版本一份輪帶
  math-report.md      數學報告（§7 產生，提交進 repo）
```

### 3.2 `title.yaml`

```yaml
schema: slots.title/v1
id: neon-orchard            # 等於目錄名，^[a-z0-9]+(-[a-z0-9]+)*$
name: 霓虹果園               # 顯示用；不進版本雜湊
grid: {reels: 5, rows: 3}
symbols:                    # 順序有意義：報告與雜湊都照這個順序
  - {code: W, id: WILD, name: 百搭星, kind: wild}
  - {code: "7", id: SEVEN, name: 七, kind: normal}
  - {code: B, id: BELL, name: 鈴鐺, kind: normal}
  # …其餘一般符號
bet:
  line_bet_options: [1, 2, 5, 10]
mechanics:                  # 依序套用；第一個必須是判獎機制
  - id: lines
    params: {min_count: 3, lines_file: lines.yaml}
paytable: paytable.yaml
versions:
  - {id: rtp96, reels: reels/rtp96.yaml, rtp: "24/25"}
  - {id: rtp94, reels: reels/rtp94.yaml, rtp: "47/50"}
  - {id: rtp92, reels: reels/rtp92.yaml, rtp: "23/25"}
default_version: rtp96
```

### 3.3 `paytable.yaml`

```yaml
# 線注倍數；未列出的連線數為 0
pays:
  WILD:   {3: 50, 4: 250, 5: 1000}
  SEVEN:  {3: 50, 4: 200, 5: 1000}
  # …
```

### 3.4 `lines.yaml`

```yaml
# 每條線在各輪取哪一列（0 = 上）
lines:
  - [1, 1, 1, 1, 1]
  - [0, 0, 0, 0, 0]
  # …
```

### 3.5 `reels/<版本 id>.yaml`

```yaml
# 每輪一個字串：以單一空白分隔的符號代碼，索引從 0 起
strips:
  - "B W 7 M L G P C L B M C G P L C B 7 M L G P C L B M G P L C"
  # …共 grid.reels 條
```

用字串而不是 YAML 清單，是為了讓一條輪帶在 diff 與複核時佔一行。

### 3.6 版本雜湊（version hash）

每個 RTP 版本有一個雜湊，涵蓋**會影響停點、盤面或倍數的欄位**，加上格式版本與款式 id 作為區隔；顯示名稱、註解、YAML 排版都不影響它。局紀錄存它，驗算與數學複核紀錄都用它指向確切的資料。
它的 32 個原始位元組也進入種子的承諾（[game-rules.md](game-rules.md) §4），所以待啟用的種子一經承諾，版本就固定了。
線注選項**不在**雜湊內：贏分 = 倍數 × 線注，線注是每局的輸入、記在局紀錄上；增減線注選項不改變任何倍數或機率，不需要重新複核（但要更新說明頁的最小與最大押注）。`rules_version` 也不在雜湊內，另記在局紀錄（[game-rules.md](game-rules.md) §9）。

```text
version_hash = hex( SHA-256( 標準文字 ) )

標準文字：以下各行依序，每行以 "\n" 結尾，UTF-8，無多餘空白
  slots.title/v1
  id=<款式 id>
  grid=<reels>x<rows>
  symbol=<code>,<id>,<kind>                    每個符號一行，照 symbols 的順序
  mechanic=<機制 id>;<機制的標準參數>          每個機制一行，照 mechanics 的順序；標準參數由機制定義（§5）
  pay=<符號 id>,<連線數>,<倍數>                照符號順序、連線數由小到大；倍數為 0 的不列
  version=<版本 id>;rtp=<既約分數 p/q>
  strip=<輪號 1 起>,<以單一空白分隔的代碼>     每輪一行
```

`lines` 機制的標準參數：`min_count=<n>;lines=<每條線以逗號分隔、線與線以 / 分隔>`，例如 `min_count=3;lines=1,1,1,1,1/0,0,0,0,0/…`。

加一個新版本不會改變既有版本的雜湊；改賠付表或線會改變全部版本的雜湊（因為結果改變了）。
第一款三個版本的雜湊與一份標準文字全文在 [titles/neon-orchard.md](titles/neon-orchard.md) §11.1，第 2 項的實作以它當測試向量。

## 4. 結構驗證

載入時全部檢查，任何一條不成立就拒絕載入，錯誤訊息帶檔名與欄位路徑。錯誤用哨兵錯誤包裝（`errors.Is` 比對），不比字串。

| # | 規則 | 哨兵錯誤 |
|---|---|---|
| V1 | `schema` 是已知的版本；`id` 符合格式且等於目錄名 | `ErrSchema` |
| V2 | `grid.reels` 在 3–6、`grid.rows` 在 1–5 | `ErrSchema` |
| V3 | 符號的 `code` 唯一，且是單一字元 `[0-9A-Z]`；`id` 唯一，符合 `^[A-Z][A-Z0-9_]*$`；`kind` 是 `normal`、`wild`、`scatter` 之一 | `ErrSymbol` |
| V4 | `wild` 至多一個；`scatter` 只有在某個機制宣告使用時才允許 | `ErrSymbol` |
| V5 | `line_bet_options` 非空、正整數、嚴格遞增、最大不超過 1000 | `ErrBet` |
| V6 | 賠付表只引用已宣告的符號；連線數在 1–`grid.reels`；倍數是非負整數；同一符號的倍數隨連線數不遞減 | `ErrPaytable` |
| V7 | 每個機制 id 都已註冊；第一個是判獎機制，其後只能是追加流程；判獎機制恰好一個 | `ErrMechanic` |
| V8 | 機制參數由該機制驗證（例：`lines` 的每條線長度等於 `grid.reels`、每格在 `0…rows−1`、線兩兩不同、`min_count` 在 2–`grid.reels`、賠付表中小於 `min_count` 的連線數倍數必須為 0） | `ErrMechanic` |
| V9 | 至少一個版本；版本 id 唯一，符合 `^[a-z0-9]+$`；`default_version` 存在 | `ErrVersion` |
| V10 | 每個版本的輪帶數等於 `grid.reels`；每條長度在 `grid.rows`–1000；只含已宣告的代碼；每個非 scatter 的符號至少出現在一條輪帶上 | `ErrReels` |
| V11 | `rtp` 是既約分數 `p/q`，`0 < p/q < 1` | `ErrVersion` |
| V12 | 每個版本由機制算出的理論 RTP（§5、§8）與宣告值**精確相等** | `ErrRTPMismatch` |
| V13 | 每局名目抽樣次數（停點 `grid.reels` 次，加上各機制在 `Validate` 宣告的上限，不含拒絕重抽）總和 ≤ 2^15（[game-rules.md](game-rules.md) §4、§16） | `ErrMechanic` |

V10 的長度上限 1000 遠小於亂數的 `n ≤ 2^32`；第一款每輪 30 格。
款式自己的設計性質（例如第一款「相鄰兩格不同」）不是引擎規則，寫在該款的規章並由該款的測試檢查。

## 5. 機制策略介面與註冊表

### 5.1 介面

以下是語意；Go 的命名與參數型別第 2 項可以調整，但方法不得超過 5 個（`interfacebloat`），也不得把款式 id 傳進機制做分支。

```go
// 定義在使用端 games/slots/internal/sim。
type Mechanic interface {
	// ID 對應資料檔的 mechanics[].id。
	ID() string
	// Validate 在載入時檢查參數與款式資料（§4 的 V8），回傳標準參數字串（§3.6）
	// 與這個機制每局最多再抽幾次（名目值，不含拒絕重抽；判獎機制通常為 0），供 V13 檢查。
	Validate(t *TitleSpec, params Params) (v Validated, err error)
	// Apply 是純函式：讀取目前的局狀態（盤面、已抽的停點、已有的贏分與事件），
	// 追加這個機制產生的贏分與事件；需要更多亂數時經 st.Draw(n) 依序抽取。
	Apply(st *SpinState) error
	// ExpectedReturn 是這個機制對某個版本的理論 RTP 的貢獻（每單位總押注的期望贏分），精確有理數。
	ExpectedReturn(t *TitleSpec, v VersionID) (*big.Rat, error)
}
```

- **判獎機制**（`lines`、第二款的 `ways`）：`Apply` 依盤面產生基本局的贏分；`ExpectedReturn` 以解析式計算（`lines` 見 §5.3）。
- **追加流程**（交件後的 `free-games`；目前沒有款式使用）：`Apply` 在判獎之後執行，可以再抽停點、組新盤面、呼叫判獎機制計算子局的贏分；`ExpectedReturn` 以解析式計算（款式的規格要寫出推導），並以蒙地卡羅交叉驗證。
- 一個版本的理論 RTP = 所有機制的 `ExpectedReturn` 加總。

### 5.2 註冊表

`id → Mechanic`。重複註冊同一個 id 是程式錯誤（建立註冊表時回傳錯誤）。資料引用未註冊的 id 時載入失敗（V7）。
第一款只用 `lines`，第二款只用 `ways`（純路數）；`free-games` 交件後才加。引擎其他部分不改；若真的需要改引擎，先向專案擁有者說明資料與策略為什麼不夠（第二款的說明見 §10）。

### 5.3 `lines` 機制

參數：`min_count`（2–`grid.reels`）、`lines_file`（線的定義，§3.4）。線數固定等於檔中的線數；總押注 = 線數 × 線注。

判獎（每條線）：

1. `w` = 從第 1 輪起連續的 wild 個數（沒有 wild 符號時為 0）。Wild 連線贏分 = `pay(wild, w)`，`w < min_count` 時為 0。
2. `w < reels` 時，`x` = 第 `w+1` 輪的符號；`n` = 從第 1 輪起連續「等於 `x` 或是 wild」的個數；符號連線贏分 = `pay(x, n)`，`n < min_count` 時為 0。
3. 這條線的贏分 = 兩者取大；輸出記下付錢的符號與連線數（取大時同分，記 wild）。
4. 輸出每一條贏分大於 0 的線：線號、符號、連線數、倍數、贏分（倍數 × 線注）。

`scatter` 符號不參與 `lines` 判獎（第一款沒有 scatter）。

理論期望值（每單位總押注）：

```text
ExpectedReturn = Σ_{t ∈ S^reels} pay_line(t) × Π_r c_{v,r}(t_r)  /  Π_r L_{v,r}
```

`pay_line(t)` 是上面 1–3 步對符號組合 `t` 的倍數。成立的理由：每條線在每一輪取的位置都是均勻停點的平移，所以符號分布是 `c_{v,r}(s)/L_{v,r}`，各輪獨立；
每條線的期望值相同，總押注是線數 × 線注，兩者的線數相消（推導見 [titles/neon-orchard.md](titles/neon-orchard.md) §7）。
實作可以逐一走過 `|S|^reels` 種組合（第一款 8⁵ = 32,768），或依輪遞迴並在權重為 0 時剪枝。

### 5.4 `ways` 機制（第二款）

參數：`min_count`（2–`grid.reels`）、`units`（1–15,625；總押注 = `units` × 線注）。標準參數：`min_count=<n>;units=<u>`。

`units` 的上限 15,625 = 5^6，和 `lines` 的線數上限相同（盤面最大 6 輪 5 列、線兩兩不同）：總押注最多 15,625 × 1,000 線注，贏分與總押注的溢位論證兩種機制共用（2026-12-10 加上；先前沒有上限，論證不成立。沒有款式受影響，`rules_version` 不變）。

判獎（每個一般符號，照 `symbols` 的順序）：

1. `c_r(s)` = 第 `r` 輪的 `rows` 格裡，是 `s` 或是 wild 的格數。
2. `n(s)` = 從第 1 輪起連續 `c_r(s) ≥ 1` 的輪數。
3. `n(s) ≥ min_count` 而且 `pay(s, n(s)) > 0` 時，路數 = `Π_{r=1..n(s)} c_r(s)`，倍數 = `pay(s, n(s))` × 路數；輸出一筆贏分：線號 0、符號 `s`、連線數 `n(s)`、倍數。
4. Wild 沒有自己的賠付（V8：賠付表裡 wild 的倍數全為 0，否則載入失敗）；scatter 不參與。不同符號的贏分各自成立、相加。

V8 另外檢查：`min_count` 與 `units` 的範圍、wild 沒有賠付、賠付表中一般符號小於 `min_count` 的連線數倍數為 0（scatter 那一列由追加流程解讀，見 §5.5）。

理論期望值（每單位總押注）：

```text
ExpectedReturn = (1/units) × Σ_s Σ_{n=min_count..reels} pay(s,n) × Π_{r=1..n} E[c_r(s)] × (n < reels ? P(c_{n+1}(s) = 0) : 1)
E[c_r(s)]      = rows × (count_r(s) + count_r(wild)) / L_r
P(c_r(s) = 0)  = （第 r 輪的 L_r 個停點中，視窗裡沒有 s 也沒有 wild 的停點數）/ L_r
```

成立的理由：符號 `s` 恰好連 `n` 輪的倍數是 `pay(s,n) × Π_{r≤n} c_r(s) × 1{c_{n+1}(s) = 0}`；任何一輪 `c_r = 0` 時乘積就是 0，所以「前 `n` 輪都有」不必另外寫。
`c_r(s)` 只由第 `r` 輪的停點決定，各輪停點互相獨立，所以乘積的期望值是各輪期望值的乘積。
`E[c_r(s)]` 只看符號數（視窗的每一列都是均勻停點的平移）；`P(c_r(s) = 0)` 看排列，逐一走過 `L_r` 個停點計數。
和 `lines` 不同，期望值與第 2 輪以後的**排列**有關；第 1 輪只出現在 `E[c_1]`，所以第 1 輪的排列不影響期望值（第二款的版本只差第 1 輪，見 [titles/neon-quarry.md](titles/neon-quarry.md) §5.3）。

### 5.5 `free-games` 機制（追加流程；交件後，目前沒有款式使用）

參數：

| 參數 | 內容 |
|---|---|
| `scatter` | 觸發的符號 id；種類必須是 `scatter` |
| `awards` | `{個數: 次數}`：基本局盤面上 scatter 的格數（任何位置都算）對應給幾轉免費遊戲 |
| `multiplier` | 免費遊戲每一筆贏分的倍數（正整數） |
| `strips_file` | 免費遊戲的輪帶（格式同 §3.5，`grid.reels` 條）；款式層級的檔，**所有 RTP 版本共用** |

scatter 本身的賠付寫在賠付表（§3.3）scatter 那一列：「連線數」讀作盤面上 scatter 的格數，所以玩家看到的賠付表一張就完整，版本雜湊照舊以 `pay=` 行涵蓋。

標準參數：`scatter=<id>;awards=<個數:次數,…>;multiplier=<m>;strips=<每輪的代碼以空白分隔、輪與輪以 / 分隔>`，個數由小到大，次數為 0 的不列。

V8 另外檢查：scatter 符號存在且種類是 `scatter`；基本局每一輪上任兩個 scatter 的距離（循環）至少 `rows`，所以每一輪的視窗最多一個、格數不超過 `reels`，賠付表的欄位裝得下；`awards` 的個數在 1–`reels`、次數是非負整數；免費輪帶每條長度在 `rows`–1000、只含已宣告的代碼、**不含 scatter**（所以免費遊戲裡不會再觸發）；`multiplier ≥ 1`。
名目抽樣次數（V13）= `reels × max(awards)`。

一局裡的步驟（接在判獎機制之後）：

1. `K` = 基本局盤面上 scatter 的格數。賠付表的 `pay(scatter, K) > 0` 時輸出一筆贏分：線號 0、符號 scatter、連線數 `K`、倍數 `pay(scatter, K)`。
2. `N = awards[K]`。`N > 0` 時依序做 `N` 轉免費遊戲；第 `i` 轉：從同一局的亂數序列接著抽第 1 到第 `reels` 輪的停點（[game-rules.md](game-rules.md) §4，接在基本局之後，`draw` 繼續遞增），用免費輪帶組盤面，交給判獎機制判獎，每一筆贏分的倍數再乘 `multiplier`。
3. 每一轉記下：轉次（1 起）、停點、盤面、贏分。總贏分包含全部免費遊戲；一局只結算一次。

理論期望值（每單位總押注）：

```text
ExpectedReturn = Σ_k P(K = k) × ( pay(scatter, k) / units + awards[k] × multiplier × EV_eval(免費輪帶) )
P(K = k)       = 各輪「視窗裡 scatter 格數」分布的卷積（各輪獨立；第 r 輪的分布逐一走過 L_r 個停點計數）
```

`EV_eval(免費輪帶)` 是判獎機制對免費輪帶的 `ExpectedReturn`（每單位總押注）。成立的理由：`N` 只由基本局的停點決定；免費遊戲的停點是之後抽的，每一次抽樣都是精確均勻、互相獨立（拒絕取樣，[game-rules.md](game-rules.md) §4），
所以每一轉的贏分 `Y_i` 同分布、互相獨立，而且與 `N` 獨立。條件在 `N` 上取期望：`E[Σ_{i=1..N} Y_i] = E[N] × E[Y]`。
不能重新觸發，所以 `N ≤ max(awards)`，沒有截斷或上限要處理。

## 6. 一局的計算管線（sim）

1. 輸入：款式模型、版本 id（種子期固定的那一個）、`K`、`nonce`、線注。
2. 依 [game-rules.md](game-rules.md) §4，第 1 到第 `reels` 輪依序抽停點。任何一次抽樣使 `draw` 到達 2^16 時，回傳哨兵錯誤 `ErrDrawBudget`，不產生結果（處理方式見 game-rules §4「抽樣次數用完」）。
3. 組盤面。
4. 依 `mechanics` 的順序呼叫 `Apply`。
5. 彙總：總贏分 = 所有贏分之和；輸出停點、盤面、贏分明細、事件、用掉的抽樣次數。

所有走訪都依宣告的順序（符號、線、機制、輪），不走訪 Go 的 map。同一組輸入在任何機器上產生逐位元相同的輸出；L1 以固定種子清單與隨機種子檢查「同輸入同輸出」。

## 7. 數學報告（第 3 項）

產生器 `games/slots/cmd/mathreport`（名稱第 3 項定），對每一款的每一個版本輸出 `titles/<id>/math-report.md`，開頭寫明「參照 GLI-19 v4.0，未經認證」。內容：

| 段落 | 方法 | 結果的形式 |
|---|---|---|
| 理論 RTP | 各機制 `ExpectedReturn` 加總 | 既約分數與百分比；與宣告值是否精確相等 |
| 賠付組合表 | 判獎機制依符號與連線數分解；只有 `lines` 提供（路數沒有單線的組合表，看各符號的貢獻） | 組合數與貢獻（整數），合計等於 RTP 的分子 |
| 全窮舉 | 走過基本局 `Π L_r` 個停輪組合，每個組合跑真正的 `Apply`；有免費遊戲時，基本局只跑判獎機制再加上免費遊戲不抽亂數的部分（scatter 的贏分、給幾轉），免費輪帶另外窮舉一次，以獨立性合成 | 命中頻率、贏分 ≥ 總押注的比例、觸發頻率、變異數（精確分數；有免費遊戲時用複合和的公式，見免費遊戲版的第二款規格 §8，[titles/neon-quarry.md](titles/neon-quarry.md) §13）、最大贏分與組合數、基本局贏分分布、各符號的貢獻 |
| 蒙地卡羅 | 走真實的開獎路徑（含拒絕取樣與免費遊戲接著抽），固定種子清單加一個隨機種子；每個種子的局數是讓 RTP 的容許半寬不超過 2 個百分點的最小 10 的次方（一百萬到一億） | RTP、命中頻率與觸發頻率是否落在容許範圍（各款規格的判準；neon-orchard §10、neon-quarry §9） |
| 版本雜湊 | §3.6 | 十六進位 |

- 窮舉的 RTP 必須與 `ExpectedReturn` 的結果逐位相等；這是判獎實作與解析式互相驗證。
- 有免費遊戲時，判獎機制在基本局與免費輪帶的部分各自與 `ExpectedReturn` 逐位相等，合成後的 RTP 與全部機制的加總逐位相等；報告裡全是精確值，唯一的估計是「一局含免費遊戲的贏分分布」，不列在報告，見各款規格。
- 命中頻率與「贏分 ≥ 總押注」只看基本局，前提是觸發的局在基本局就已經贏到總押注；產生報告時檢查，不成立就拒絕產生。
- CI 重新產生報告並 `git diff --exit-code`；資料改了報告沒更新就失敗。
- 複核紀錄（`games/slots/docs/math-review/`）記下被複核的版本雜湊；conformance 檢查每個上架版本的雜湊都有對應的複核紀錄。

## 8. 載入時的檢查

伺服器啟動時載入全部款式；任何一款不通過 §4（含 V12）就拒絕啟動，並在日誌寫明款式、版本與原因。
V12 在載入時以解析式計算，第一款是 3 個版本 × 32,768 種組合，成本可以忽略；追加流程的解析式若成本高，改為比對數學報告中記錄的精確值與版本雜湊。

## 9. 版本與相容

- `schema: slots.title/v1`：欄位只增不改；不相容的格式開 `v2`，引擎同時支援到舊款式全部遷移。
- `rules_version`（[game-rules.md](game-rules.md) §13）改變時，既有款式的數學報告全部重新產生並重新複核。線上的種子期不換期，照自己的 `rules_version` 續用到玩家換種子或序號用完（game-rules §10）：引擎要同時跑得動新舊兩個 `rules_version`，舊的要保留到沒有種子期在用、也沒有保留中的待啟用種子為止。
- 已經出現在局紀錄裡的版本雜湊，其資料永遠可以從 repo 歷史取回，驗算才做得到；所以不刪除、不改寫已上線版本的資料檔，要改就加新版本。

## 10. 第二款需要的引擎改動（D-2026-12-09-S2-01 同意）

§5.2 說第二款只加機制、引擎不改；`ways` 做得到，`free-games` 做不到。
§5.1 的介面本來就允許追加流程「再抽停點、組新盤面、呼叫判獎機制計算子局的贏分」並輸出事件，但第一版的實作只做了第一款用得到的部分：一局的工作區只能用版本自己的輪帶設停點、追加流程在載入時拿不到判獎機制、一局的結果只有一個盤面。免費遊戲在同一局裡有多個盤面，所以要補齊：

| # | 缺什麼 | 為什麼資料與機制補不了 | 改哪裡（估計行數，不含測試） |
|---|---|---|---|
| 1 | 追加流程叫不到判獎機制，也不能換輪帶 | 機制在載入時各自編譯，互相看不到；`free-games` 要用款式的判獎機制判免費遊戲的盤面，也要它的 `ExpectedReturn` 算免費輪帶的期望值。一局的工作區設停點時只認版本的輪帶 | 載入器把編譯好的判獎機制交給追加流程；工作區多一個「用另一組輪帶設停點」的方法（sim、engine，約 60 行） |
| 2 | 一局的結果只有一個盤面 | 免費遊戲每一轉的停點與盤面要記下來，玩家才看得到、才能驗算（[game-rules.md](game-rules.md) §9 第 4 步要求停點、盤面、贏分與紀錄完全相同） | 結果與局紀錄多一個「子局」清單（轉次、停點、盤面、贏分）；協定的 Round 加一個新欄位（向後相容，第一款永遠是空的）；前端的解碼（sim、settle、proto、web/net，約 120 行） |
| 3 | 數學報告只會窮舉一個判獎機制 | 有追加流程時，窮舉只能涵蓋基本局（追加流程要抽亂數，窮舉的工作區沒有亂數來源），免費遊戲用解析式，變異數要用複合和的公式（免費遊戲版的第二款規格 §8，見 [titles/neon-quarry.md](titles/neon-quarry.md) §13） | mathreport（約 150 行） |
| 4 | 前端只認得第一款 | 款式寫死在前端；第二款要自己的入口、主題檔、路數的中獎標示、免費遊戲的播放 | web（約 400 行，另有主題檔與占位圖） |

第 4 項不論做不做免費遊戲都要做；第 1–3 項只為免費遊戲。
2026-12-10 照交付項的規則拿掉免費遊戲，降為純路數：第二款只用 `ways` 機制與資料（輪帶見 [titles/neon-quarry.md](titles/neon-quarry.md) §5）。已合併的第 1、2 項（#102）與第 4 項（#125）留著，第一款零差異；第 3 項與 `free-games` 延到交件後。
`rules_version` 不變：§4 的亂數、第一款的判獎與結算都沒有改變；新機制的語意由機制 id 與標準參數進版本雜湊（§3.6）。
