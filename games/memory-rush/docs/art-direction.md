# 美術方向與素材規格

畫面、HUD、動效與素材的規格。實作規則（圖集、BitmapText、物件池、DPR）見 [frontend.md](../../../docs/frontend.md)；目標物數值（半徑、倍率）以 [spec/game-rules.md](spec/game-rules.md) §5 為準，本檔不重定義。

**素材之後才生成**：開發時先用 §12 的程式繪製幾何占位，遊戲照樣可玩、可測；素材由 AI 依 §10 的提示詞生成，經 §11 自審後才換上。

## 1. 方向

**「主機板上的漁場」**：整個場地是一塊俯視的電路板，目標物是在板上游走的零件，玩家的砲台是插在板邊的四個 I/O 埠。

| 原則 | 意思 |
|---|---|
| 從材料出發 | 顏色與質感直接取自電路板：防焊漆、銅箔走線、金手指、絲印白字、焊點。不用泛用的霓虹賽博風。 |
| 行情是主角 | 唯一大膽的地方留給行情：價格走勢畫成一條**在板上即時延伸的銅箔走線**，漲價時走線發熱變紅。其他元素收斂。 |
| 台股配色 | 漲紅跌綠（台灣慣例，與歐美相反），但一律搭配 ▲▼ 符號，不靠顏色單獨傳達。 |
| 魚機的爽快感不打折 | 打擊回饋要「重」：命中閃白、擊殺碎裂、派彩數字彈跳、大獎全畫面震動。科技感只是外皮。 |
| 一眼認得 | 五種目標物的**輪廓**各不相同，灰階下也能分辨（§5）。 |

設計檢討（避免模板化）：初版考慮「深黑底＋螢光綠」的駭客風，那是任何科技題材都會得到的預設答案，改成防焊漆藍綠＋銅金，材料感直接來自主題本身；HUD 原本想用等寬字標籤，改為絲印風格的標註，與電路板語彙一致。

## 2. 色票

| 名稱 | 色值 | 用途 |
|---|---|---|
| 防焊漆 | `#0F3B3F` | 場地底色 |
| 防焊漆暗 | `#082427` | 場地邊緣、HUD 底板（不透明：半透明時底下經過亮的物件，銅箔與漲價紅的文字會低於 4.5:1） |
| 銅箔 | `#C8763A` | 走線、砲台金屬、行情走勢（平盤） |
| 金手指 | `#F2C14E` | 派彩數字、籌碼、記憶體金手指、大獎 |
| 絲印白 | `#E9EDE4` | 主要文字、標註、輪廓 |
| 漲價紅 | `#FF4B55` | 上漲、原廠減產新聞、Boss 警告 |
| 跌價綠 | `#2FC98B` | 下跌、砍單新聞 |
| 可疑紫 | `#B57BFF` | 翻新貨的閃爍光暈（唯一使用處） |

四個座位的識別色（砲台環、子彈尾跡、名牌）：0 `#4FC3F7`、1 `#F2C14E`、2 `#FF8A65`、3 `#AED581`。自己的座位額外加白色外框。

對比（WCAG，2026-12-08 實測）：對防焊漆暗，絲印白 13.70:1、金手指 9.69:1、跌價綠 7.62:1、漲價紅 4.95:1、銅箔 4.73:1；銅箔與漲價紅對防焊漆只有 3.56:1、3.72:1，在場地上只能當圖形。完整清單在 `art/styles/memory-rush/tokens.json` 的 `contrast`。

## 3. 字體

| 用途 | 字體 | 備註 |
|---|---|---|
| 數字、倒數、派彩、行情 | 俐方體 11 號（像素風，含中文） | 轉成 `BitmapText` 字型（數字、符號、常用字子集），整數倍縮放保持銳利 |
| 說明、結算、驗牌畫面 | Noto Sans TC | DOM 覆蓋層，子集化 |

字級（以 1600×900 邏輯場地計）：派彩彈跳 44、倒數 40、籌碼 28、行情價 22、標註 16、說明內文 16（行高 1.6）。
兩套字體授權皆以 SIL OFL 為準，下載時確認（[references.md](../../../docs/references.md) §6 第 8 項）。

## 4. 版面與 HUD

邏輯場地 1600×900，自己的砲台永遠在下方（座位 2、3 旋轉 180°，見 game-rules §4）。

```text
┌────────────────────────────────────────────────────────────────────┐
│ [對手2 名牌·籌碼]  ⌂砲台2         倒數 01:12        ⌂砲台3 [對手3]   │
│                                                    seed 承諾 ab12… │
│                                                                    │
│        ▭ ▭ ▭   (記憶卡群)          ▬▬▬ (記憶體)                     │
│                       ▰ (SSD)                 ◈ (翻新貨，閃)        │
│                                                                    │
│ ┌行情──────────────────────┐                                       │
│ │ 卡 1.12▲ 憶 1.31▲ SSD 0.94▼ 翻 1.05▲ 顯 1.62▲ │ ← 銅箔走線延伸      │
│ └──────────────────────────┘    [新聞：原廠減產！記憶體 +45%]        │
│                                                                    │
│ [庫存 卡12 憶5 SSD2 翻0 顯0]  ⌂我的砲台   ⌂砲台1 [對手1]  [押注 1 2 5]│
│  籌碼 1,042   分數 1,388                                            │
└────────────────────────────────────────────────────────────────────┘
```

| 元件 | 內容 | 規則 |
|---|---|---|
| 四座位砲台 | I/O 埠造型底座 + 可旋轉砲管；名牌（名稱、籌碼、bot 標記） | 砲管角度以合法範圍夾住；開火時後座 4 px、砲口火光 2 幀 |
| 行情 | 五種零件的現價（x.xx 倍）、▲▼、迷你走勢；場地底部一條銅箔走線畫出「目前最熱」零件的走勢 | 每 tick 更新數值，但數字滾動以 150 ms 緩動；新聞彈出 2 秒（對應 40 tick 爬升期） |
| 庫存 | 五格，各顯示單位數與「依現價估值」 | 擊殺入庫時對應格跳一下 |
| 倒數 | 秒數；剩 30 秒（Boss）轉紅並脈動；剩 10 秒每秒一聲 | |
| 押注 | 1／2／5 三顆按鈕，目前押注高亮；鍵盤 1、2、3 切換 | 按鈕 ≥ 44 px |
| 承諾 | 右上角小字 `sha256(seed)` 前 8 碼，點擊展開全文與說明 | 讓「驗牌」從開局就被看見 |
| 連線 | 延遲 ms 與訊號格；去同步計數只在開發模式顯示 | |

## 5. 目標物外型

輪廓優先，細節其次。尺寸以 game-rules §5 的命中半徑為基準，貼圖外框略大（命中圓內切）。

| 目標 | 輪廓 | 細節 | 動態 |
|---|---|---|---|
| 記憶卡（2x） | 小方塊、右上切角（SD 卡式） | 左側一排短金屬接點、中央無字標籤 | 成群游動，輕微左右擺 |
| 記憶體（5x） | 長條（約 4:1），下緣一整排**金手指** | 上方 8 顆黑色顆粒、中間缺口 | 沿路徑順向，緩慢翻轉 |
| SSD（10x） | 扁長條（M.2 式，約 3:1），一端半圓缺口 | 2–3 顆晶片、一顆控制器 | 快，帶殘影尾跡 |
| 翻新貨（標示 30x） | 與記憶體／SSD 相近但**稍歪斜**，邊緣有膠痕 | 標籤印著「全新」但貼歪；外圈可疑紫光暈 | **閃爍**：每 0.6 秒光暈明滅一次、偶爾抖動 1 幀。真假外觀完全相同（規則要求） |
| 顯示卡 Boss（100x） | 大塊（約 2.2:1），**雙風扇** | 散熱鰭片、背板、PCIe 金手指 | 風扇持續旋轉；受擊時風扇加速、冒熱氣；登場時全畫面警告條 |

不得出現任何真實品牌名、型號、商標或與特定產品可混淆的外型（憲法第 12 條）。

## 6. 動效與打擊回饋

| 事件 | 回饋 | 時長 |
|---|---|---|
| 開火 | 砲口火光、砲管後座、子彈尾跡（座位色） | 即時（預測，netcode §6） |
| 被拒 | 砲口冒一縷灰煙、子彈消散、押注按鈕抖一下 | 200 ms |
| 命中未擊殺 | 目標閃白 1 幀 + 縮放 0.92→1、銅色火花 6 顆 | 120 ms |
| 擊殺 | 目標碎成 4–6 片晶片碎屑；金色數字 `+bet×M` 彈出上飄；碎屑飛向擊殺者的庫存格 | 600 ms |
| 翻新貨揭曉真品 | 紫光轉金、「真品！」字樣 | 800 ms |
| 翻新貨揭曉假貨 | 碎成灰、跳出「假貨」印章、數字 `+0` | 800 ms |
| 大獎（≥ 30x） | 全畫面金色閃光 + 震動 6 px | 500 ms |
| Boss 擊殺 | 慢動作 300 ms → 爆炸 → 金幣雨（ParticleContainer）→ 擊殺者名牌放大 | 1.5 s |
| 行情新聞 | 跑馬燈從右滑入；對應零件的價格數字變色並持續發熱 2 秒 | 2 s |

**時機**：命中與擊殺特效只在 `renderTick` 越過事件 tick 時播放（netcode §5），不提前。
**音效**（若有）：命中「喀」、擊殺「碎」、派彩「叮」、大獎疊加和弦；音量預設 60%，有靜音鍵。

## 7. 結算與「我要驗牌」畫面

**結算**（DOM 覆蓋層，tick 1800 後 0.5 秒出現）：

```text
┌──────────── 本局結算 ────────────┐
│ 名次  玩家     籌碼   庫存估值  分數  │
│  1   你       1,042    +346   1,388 │
│  2   bot-A      988    +210   1,198 │
│  …                                   │
│ 結算行情：卡 1.12 憶 1.31 SSD 0.94 … │
│ [再來一局]  [我要驗牌]  [下載重播]     │
└──────────────────────────────────────┘
```

**我要驗牌**：按下後逐項打勾，每項可展開看細節：

| 項目 | 顯示 |
|---|---|
| 種子承諾 | `sha256(公開種子) = 開局承諾` ✔／✘，並列兩串雜湊 |
| 行情 | 1800 tick 重算曲線與收到的行情疊圖，差異 0 筆 |
| 生成 | 「N 波、M 隻目標全部吻合」 |
| 擲骰 | 「你的 K 次命中，每次的擲骰值與門檻」可捲動表格 |
| 翻新貨 | 每隻翻新貨的真假重算 |
| 分數 | 逐人重算 |
| 二級（若有） | WebAssembly 重跑物理，比對每秒狀態雜湊 |

文案用使用者語言：「這一局的隨機結果在開局前就已鎖定，你可以自己重算一遍」，並附誠實聲明（game-rules §12）。失敗時明確說哪一項、哪個 tick 不符，不用「驗證失敗，請稍後再試」。

## 8. 行動版與無障礙

- 橫向為主；直向顯示轉向提示。觸控：拖曳瞄準、放開射擊；押注按鈕放在拇指可及的右下。
- 低階裝置自動切 `@0.5x` 圖集並關閉全畫面濾鏡（frontend §10）。
- `prefers-reduced-motion`：關閉畫面震動、翻新貨閃爍改為靜態虛線外框、Boss 慢動作取消。設定頁也可手動切換。
- 色彩不是唯一資訊：漲跌附 ▲▼；座位除顏色外有編號；翻新貨除紫光外有「?」角標。
- 閃爍頻率 < 3 Hz（翻新貨 0.6 秒週期 ≈ 1.7 Hz），避免光敏風險。
- DOM 覆蓋層（結算、驗牌、設定）可完整鍵盤操作、焦點可見；遊戲中鍵盤：方向鍵微調角度、空白鍵開火、1/2/3 押注。

## 9. 素材清單

尺寸為 `@1x`（對應 1600×900 邏輯場地）；另產 `@0.5x`。全部 PNG、透明背景，打包進圖集。

| 編號 | 素材 | 尺寸 (px) | 狀態／影格 |
|---|---|---|---|
| A01 | 記憶卡 | 56×56 | 一般 1、受擊白 1 |
| A02 | 記憶體 | 128×40 | 一般 1、受擊白 1 |
| A03 | SSD | 112×40 | 一般 1、受擊白 1、殘影 1 |
| A04 | 翻新貨 | 120×44 | 一般 1、光暈 4 影格（明滅循環）、受擊白 1、「真品」1、「假貨」印章 1 |
| A05 | 顯示卡 Boss 本體 | 300×136 | 一般 1、受損 1、受擊白 1 |
| A06 | 顯示卡風扇 | 64×64 | 1 張（程式旋轉） |
| A07 | 晶片碎屑 | 16×16 | 6 種形狀 |
| A08 | 銅色火花 | 12×12 | 4 影格 |
| A09 | 金幣 | 24×24 | 6 影格旋轉 |
| A10 | 砲台底座（I/O 埠） | 120×64 | 4 座位色各 1 |
| A11 | 砲管 | 24×72 | 1（程式上色）、火光 2 影格 |
| A12 | 子彈 | 12×12 | 4 座位色；尾跡由程式繪製 |
| A13 | 場地背景（電路板） | 1600×900 | 1（不進圖集，獨立貼圖） |
| A14 | HUD 底板九宮格 | 96×96 | 1 |
| A15 | 押注按鈕 | 88×88 | 一般／選中／按下 |
| A16 | 新聞跑馬燈底條 | 640×48 | 漲（紅）／跌（綠） |
| A17 | Boss 警告條 | 1600×80 | 1 |
| A18 | 結算獎牌 | 64×64 | 金銀銅 + 第四名 |
| A19 | 遊戲 Logo「搶記憶體」 | 640×200 | 1 |
| A20 | 圖示（靜音、設定、驗牌、重播） | 48×48 | 各 1 |

## 10. 生成提示詞

共同前綴（每個提示詞都加）：

> 2D game sprite, top-down view, clean vector-like shading with subtle bevel, printed-circuit-board aesthetic, palette limited to deep teal solder mask #0F3B3F, copper #C8763A, gold #F2C14E, off-white silkscreen #E9EDE4, transparent background, centered, no text, no logo, no brand name, no watermark, crisp edges, readable at small size.

| 編號 | 主體提示詞 |
|---|---|
| A01 | a tiny square memory card with one clipped top-right corner, row of short gold contacts on the left edge, blank label, 1:1 |
| A02 | a long rectangular RAM stick, ratio 4:1, eight black chips on top, full row of gold edge-connector fingers along the bottom edge, small notch in the connector, flat top-down |
| A03 | a slim M.2-style solid state drive, ratio 3:1, half-circle notch at one end, two memory chips and one controller chip, sleek |
| A04 | a slightly crooked refurbished RAM-like module, label sticker applied askew, faint glue residue around edges, looks almost genuine but suspicious, subtle purple #B57BFF glow outline |
| A05 | a large graphics card seen from above, ratio 2.2:1, two circular fan openings (fans omitted, empty holes), heatsink fins visible at edges, backplate, gold PCIe edge connector, imposing boss feel |
| A06 | a single cooling fan with seven curved blades, dark grey with copper hub, 1:1, rotationally symmetric |
| A07 | six small irregular shards of a broken black chip with tiny gold pins, sprite sheet in one row |
| A08 | small copper-orange electric spark burst, four animation frames in one row, growing then fading |
| A09 | a gold coin with an embossed chip icon, six rotation frames in one row |
| A10 | a sturdy I/O port shaped turret base, metal housing with copper trim, ring accent colored {座位色}, top-down |
| A11 | a short cannon barrel styled like a gold-plated connector pin, top-down, pointing up |
| A13 | full motherboard background, deep teal solder mask, faint copper traces branching across, scattered solder pads and silkscreen outline marks, low contrast so sprites stand out, darker vignette at edges, 16:9 |
| A17 | horizontal warning banner, red #FF4B55 and black diagonal hazard stripes with circuit trace pattern, no text |
| A19 | bold game logo lettering of the Chinese characters 搶記憶體, letters built from copper circuit traces and gold contacts, slight glow（文字由 AI 生成易錯字，必要時改以字型排版＋AI 生成裝飾） |

其餘（A12、A14–A16、A18、A20）以程式或向量繪製即可，不必 AI 生成。

## 11. 生成後自審清單

由 `asset-reviewer` 代理（[ai-workflow.md](../../../docs/ai-workflow.md)）與人各看一次；`/asset-review <檔案>` 會依此表輸出結果。

| 項目 | 通過條件 | 可自動檢查 |
|---|---|---|
| 可辨識 | 縮到實際顯示尺寸（含 `@0.5x`）並轉灰階，五種目標仍能一眼分辨 | 半自動：產出對照圖供審 |
| 風格一致 | 同一組素材放在一張對照圖上，光源方向、描邊、飽和度一致 | 人工 |
| 色票 | 主要顏色落在 §2 色票 ΔE < 10 | 是（`scripts/check-palette.py`，待寫） |
| 無品牌 | 無任何可辨識的文字、logo、型號、與真實產品可混淆的外型 | 人工 + OCR 掃描須為空 |
| 透明背景 | 有 alpha 通道；四角像素 alpha = 0；無白邊（邊緣半透明像素不偏白） | 是 |
| 尺寸 | 與 §9 一致；寬高為偶數；影格等寬 | 是 |
| 翻新貨公平性 | 真假無任何外觀差異（只有一套素材） | 是（同一檔案） |
| 閃爍 | 光暈循環 < 3 Hz | 是（影格數 × 播放速率） |
| 檔案大小 | 圖集單張 ≤ 2048²；PNG 經壓縮 | 是 |

不通過就重生成或手修，並在 [lessons.md](../../../docs/lessons.md) 記錄若是同一類問題重複出現（例如模型一直畫出品牌字樣 → 提示詞加強並加 OCR 檢查）。

## 12. 占位幾何規格（素材完成前）

以 PixiJS `Graphics` 繪製一次後 `generateTexture` 成貼圖再用（避免數百個 Graphics，見 frontend §7）。尺寸與 §9 相同，讓換素材時不必改碰撞或版面。

| 目標 | 占位畫法 |
|---|---|
| 記憶卡 | 56×56 圓角 4 的方塊，右上切角 14 px；填銅箔色，左側 4 條金色短線 |
| 記憶體 | 128×40 矩形；下緣 6 px 高金色條帶，上方 8 個黑色小方塊 |
| SSD | 112×40 矩形，一端半圓缺口；填絲印白 70%，中間 3 個深色方塊 |
| 翻新貨 | 同記憶體但旋轉 4°；外圈可疑紫 3 px 描邊，透明度 0.4↔1 以 0.6 s 循環；右上「?」角標 |
| 顯示卡 Boss | 300×136 深灰矩形；兩個直徑 96 的圓（風扇），內畫 7 條放射線並旋轉；下緣金色條帶 |
| 子彈 | 半徑 6 的座位色圓 |
| 砲台 | 半徑 40 的座位色圓環 + 24×72 矩形砲管 |
| 命中圈（僅開發模式） | 以 game-rules §5 的半徑 + 6 px 畫細白圈，方便對照碰撞 |

占位版本同樣要通過「灰階下五種輪廓可分辨」這一條。
