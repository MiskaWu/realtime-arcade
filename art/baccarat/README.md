# 百家樂遊戲素材

規格在 [art-direction.md](../../games/baccarat/docs/art-direction.md) §8–§10，請求檔在 [requests/baccarat/](../requests/baccarat/)，風格參考在 [styles/baccarat/](../styles/baccarat/)（擁有者 2026-12-09 選定）。

素材聲明：AI 生成，來源見下表。生成圖用於公開 repo 與作品集的授權條件待查證（`docs/handoff/09` §4），查證前維持這句聲明。
審查狀態：每張都經 easel 自審與 `asset-reviewer`（§10）審過；**自動接受，待擁有者過目**。

## 檔案怎麼來的

```text
art/<easel 素材>/v<N>.png        easel 原圖（只在擁有者本機，不進版控）
  └─ baccarat.py extract ─→ art/baccarat/source/<名稱>.png   裁切、清殘影、補滿不透明（進版控，最多 4 倍於 @1x）
       └─ baccarat.py build ─→ games/baccarat/web/src/assets/*.webp   縮到 §8 尺寸、絨布平均色校到色票
            baccarat.py check   §10 可機器檢查的項目
```

指令在 repo 根目錄跑：`uv run --project art/tools python art/tools/baccarat.py {extract|build|check}`。
沒有 easel 原圖的機器只能跑 `build` 與 `check`。

## 清單

產生工具一律是 easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證），參考圖是 `art/styles/baccarat/hero.png`；日期都是 2026-12-09。

| 檔案（source） | easel 素材 | 版本 | 原圖尺寸 | 提示詞摘要 | 自審結果 |
|---|---|---|---|---|---|
| `felt-player.png`、`felt-banker.png`、`felt-tie.png`（B01） | `bac-felt-sheet` | v1 | 2056×765 | 三塊方形絨布一列、純黑寬間隔：藍 `#1B3A7A`、酒紅 `#7A1626`、綠 `#0F5A3A`，平光、無聚光無暗角 | 通過。藍略亮，build 把三塊的平均色平移到色票，紋理不變 |
| `chip-20.png`、`chip-100.png`、`chip-500.png`、`chip-1000.png`（B02） | `bac-chips` | v1 | 2172×724 | 四枚俯視黏土籌碼一列、透明底：八個白嵌片、黃銅內環、中央留空 | 通過。金色那枚原圖邊緣有一圈細紅，extract 清殘影後 check 的白邊與四角都過 |
| `card-back.png`（B03） | `bac-card-back` | v1 | 1060×1484 | 單張 5:7 牌背：米白邊、深藍底、黃銅菱格與內框，上下左右對稱 | 通過。上下各有一個游離小點，extract 只取最大的物件 |

## 生成額度

第二階段（百家樂與老虎機合計）上限 40 次。百家樂用了 6 次：上表 3 次，風格組 3 次（hero 改版、moodboard、components，見 `art/styles/README.md`）。

## asset-reviewer 的意見與處理

2026-12-09 審過 8 張（`source/` 與 `web/src/assets/` 各一份），全部通過、沒有擋交付的項目。不擋的建議與處理：

| 建議 | 處理 |
|---|---|
| 牌背 webp 39.6 KB，離單張 40 KB 上限只差 0.4 KB | 牌背改用品質 80（`QUALITY`），降到 30 KB，上限不動 |
| 牌背菱格上下相位沒有鏡像對齊（上下翻轉差異平均 36.8） | 接受：審查者並排看過肉眼幾乎看不出，翻牌前半段也看不出破綻；重生成時再加對稱要求 |
| 籌碼左上的光源差只有約 10 級，立體感比 hero 略平 | 接受：不影響辨識 |
| 「1000」的數字很寬，幾乎碰到左右嵌片（審查者建議字級縮 8 到 10%） | 改成只對這一枚收緊字距 −0.06em，字級不變，四枚面額字一樣大 |
| 籌碼顏色沒有逐色量色差 | 不做：§10 只要求絨布的自動檢查；面額靠數字辨識，顏色是輔助 |
