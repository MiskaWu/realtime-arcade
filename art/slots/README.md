# 老虎機遊戲素材

兩款（霓虹果園 `neon-orchard`、霓虹礦坑 `neon-quarry`）共用。規格在 [art-direction.md](../../games/slots/docs/art-direction.md) §8–§11，請求檔在 [requests/slots/](../requests/slots/)，風格參考在 [styles/slots/](../styles/slots/)（擁有者 2026-12-09 選定風格稿 A「霓虹燈管」）。

素材聲明：AI 生成，來源見下表。生成圖用於公開 repo 與作品集的授權條件待查證（`docs/handoff/09` §4），查證前維持這句聲明。
審查狀態：每張都經 easel 自審與 `asset-reviewer`（§10）審過；**自動接受，待擁有者過目**。

## 檔案怎麼來的

```text
art/<easel 素材>/v<N>.png        easel 原圖（只在擁有者本機，不進版控）
  └─ slots.py extract ─→ art/slots/source/<款式>/<名稱>.png   符號只留燈管本體加 3 px 過渡、依投影切開；背景縮到 2 倍（進版控）
       └─ slots.py build ─→ games/slots/web/src/assets/<款式>/<名稱>.webp   符號 256×256、背景 1920×1080
            slots.py check   §10 可機器檢查的項目
```

指令在 repo 根目錄跑：`uv run --project art/tools python art/tools/slots.py {extract|build|check}`。
沒有 easel 原圖的機器只能跑 `build` 與 `check`。

## 清單

產生工具一律是 easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證）；日期都是 2026-12-09。

| 檔案（source） | easel 素材 | 版本 | 原圖尺寸 | 參考圖 | 提示詞摘要 | 自審結果 |
|---|---|---|---|---|---|---|
| `neon-orchard/` 八個符號（S01） | `slots-orchard-symbols` | v1 | 1774×887 | `styles/slots/hero.png` | 4 × 2 透明底；彎玻璃燈管描邊加內發光；星、七、鈴鐺、西瓜、葡萄、李子、檸檬、櫻桃，外形各不相同 | 通過。去背後的光暈留有雜斑且相連，extract 只留本體，光暈改由 CSS 畫 |
| `neon-orchard/bg.png`（S02） | `slots-orchard-bg` | v1 | 1672×941 | `styles/slots/hero.png` | 正面的深梅黑磚牆，洋紅與青光只從左上、右下角漏進來；中央 70% 最暗最平 | 通過。轉輪區平均相對亮度 0.0016 |
| `neon-quarry/` 十個符號（S03） | `slots-quarry-symbols` | v1 | 1942×809 | `styles/slots/hero-quarry.png`、S01 原圖 | 5 × 2 透明底，同一種燈管；鑽石、紅寶石、祖母綠、藍寶石、礦燈、A、K、Q、J、礦車 | 通過。剪影最像的是紅寶石與礦車 0.86，肉眼分得開 |
| `neon-quarry/bg.png`（S04） | `slots-quarry-bg` | v1 | 1672×941 | `styles/slots/hero-quarry.png`、S02 原圖 | 正面的礦坑隧道，支撐木在左右邊緣；青光左上、琥珀燈右下；中央 70% 最暗 | 通過。轉輪區平均相對亮度 0.0027 |
| `neon-quarry/bg-free.png`（S04） | `slots-quarry-bg` | v2（以 v1 為底） | 1672×941 | — | 構圖不變，只把燈光換成暖金，給免費遊戲用 | 通過。轉輪區平均相對亮度 0.0019 |

## 生成額度

第二階段（百家樂與老虎機合計）上限 40 次，兩款合計用了 14 次。老虎機 8 次：上表 5 次（礦坑背景兩版），風格組 3 次（礦坑主視覺改版、moodboard、components，見 `art/styles/README.md`）。

## asset-reviewer 的意見與處理

2026-12-10 審過 21 張（兩款的符號與背景；重跑 `slots.py check` 全過），全部通過、沒有擋交付的項目。不擋的建議與處理：

| 建議 | 處理 |
|---|---|
| 果園百搭星在 64 px 灰階下偏暗：內部是暗青色，只有描邊亮，比七與鈴鐺低調 | CSS 的光暈給百搭加一層（art-direction §5），讓它和七一樣跳；重生成時提示詞加「星的內部填色和七一樣亮」 |
| 礦坑礦燈的光束邊緣糊，像不透明的污點，不如其他燈管銳利 | 接受：64 px 下只是一團亮光，不影響辨識；重生成時改成「燈只畫一圈亮芯，不畫發散光束」 |
| 礦坑字牌的燈管比果園符號粗，礦燈與礦車的立體感也較厚 | 接受：字牌是單筆燈管，粗一點才讀得出；審查者註明是主觀判斷、沒有量測 |
| 李子與檸檬是最像的一對（剪影 0.82） | 接受：64 px 灰階分得出（李子圓、深，檸檬尖、亮）；之後要縮到 48 px 時先調這一對的明度差 |
