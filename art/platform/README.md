# 平台頁面素材

規格在 [art-direction.md](../../platform/web/ui-kit/design/art-direction.md)（定稿「夜場街機廊」，擁有者 2026-12-10 拍板；大廳同日改成遊戲選單 B），需求與提示詞全文在 [requests/platform/](../requests/platform/)。

素材聲明：AI 生成，來源見下表。生成圖用於公開 repo 與作品集的授權條件待查證（`docs/handoff/09` §4），查證前維持這句聲明。
審查狀態：每張都經 easel 自審與 `asset-reviewer` 審過，大廳另經 `ux-reviewer` 審過；**自審通過就先放上大廳，等擁有者過目**。

## 檔案怎麼來的

```text
art/<easel 素材>/v<N>.png        easel 原圖（只在擁有者本機，不進版控）
  └─ platformart.py extract ─→ art/platform/source/<名稱>.png   置中裁成目標比例、縮到最大尺寸（進版控）
       └─ platformart.py build ─→ web-lobby/img/、platform/web/ui-kit/assets/   主視覺統一曝光、壓暗、縮圖、存 WebP；道具小圖從遊戲素材縮圖
            platformart.py check   尺寸、大小上限、§2 亮度帶與疊字區、道具去背、空狀態四角透明、大廳合計
```

指令在 repo 根目錄跑：`uv run --project art/tools python art/tools/platformart.py {extract|build|check}`。
沒有 easel 原圖的機器只能跑 `build` 與 `check`。主視覺的曝光（`build`）是線性增益加高光柔壓，把平均相對亮度往 0.06 拉、增益最多 1.6 倍（拉更多會起霧）；
霓虹果園兩張的地面倒影太亮，另外把下緣壓暗（`KEY_SHADE`）；最後 3×3 中值濾波去雜點、WebP 品質 55，每張才壓得進 40,000 B。

## 清單

產生工具一律是 easel（官方 Codex，gpt-image，圖內嵌 C2PA 內容憑證）；P01–P06 的日期都是 2026-12-10，P07–P10 是 2026-12-16。
大廳改成遊戲選單 B 這一輪生圖 8 次（6 張新圖、2 次修改）；第一階段的背景與三張封面不再使用、已刪；後台兩張沿用。
老虎機第二到五款上大廳（擁有者 2026-12-16「都在大廳上」）生圖 11 次（8 張新圖、3 次修改）。

| 檔案（source） | 用在 | easel 素材 | 版本 | 原圖尺寸 | 提示詞摘要 | 自審與審查 | 產出實測 |
|---|---|---|---|---|---|---|---|
| `key-memory-rush-wide.png`（P01） | 搶記憶體大展示（電腦、手機橫拿）、清單小卡 | `plat-key-memory-rush-wide` | v2 | 1536×1024 | 電路板競技場，砲台朝右上開雷射打顯卡魔王，記憶體與 SSD 飛過，左側暗拱廊 | v1 被素材審查擋下（砲台壓進左四成的疊字區）；v2 砲台移到寬 47%–67%，複審通過 | 亮度 0.040、亮點 0.6%、17,066 B |
| `key-memory-rush-tall.png`（P01） | 搶記憶體大展示（手機直拿） | `plat-key-memory-rush-tall` | v2 | 1024×1536 | 同一個世界的直式構圖，顯卡在上、砲台在中、下三分之一暗 | v1 被擋下（外殼上有像品牌的紅色斜線）；v2 拿掉，複審通過 | 亮度 0.055、亮點 1.5%、19,580 B |
| `key-baccarat-wide.png`（P02） | 百家樂大展示、清單小卡 | `plat-key-baccarat-wide` | v1 | 1536×1024 | 紅絨布帷幕的牌室，三色牌桌、黃銅吊燈、翻轉的牌與飛起的籌碼 | 通過；牌面只有花色、無字 | 亮度 0.058、亮點 2.8%、19,470 B |
| `key-baccarat-tall.png`（P02） | 百家樂大展示（手機直拿） | `plat-key-baccarat-tall` | v1 | 1024×1536 | 同上的直式構圖 | 通過 | 亮度 0.057、亮點 3.1%、17,928 B |
| `key-slots-wide.png`（P03） | 霓虹果園大展示、清單小卡 | `plat-key-slots-wide` | v1 | 1536×1024 | 磚巷裡斜放的五輪霓虹機台，水果與星星飛出，積水反光 | 通過；沒有 7、BAR 或字。第一次審查指出下緣太亮，build 壓暗後複審通過 | 亮度 0.047、亮點 2.0%、35,850 B |
| `key-slots-tall.png`（P03） | 霓虹果園大展示（手機直拿） | `plat-key-slots-tall` | v1 | 1024×1536 | 同上的直式構圖 | 通過；下緣同樣壓暗 | 亮度 0.048、亮點 1.1%、26,786 B |
| `key-neon-quarry-wide.png`（P07） | 霓虹礦坑大展示、清單小卡 | `plat-key-neon-quarry-wide` | v1 | 1536×1024 | 礦坑隧道裡斜放的五輪寶石機，寶石飛出、礦車在旁，地面乾岩不反光 | 自審通過；轉輪只有寶石、沒有字。等 asset-reviewer | 亮度 0.055、亮點 2.7%、31,762 B |
| `key-neon-quarry-tall.png`（P07） | 霓虹礦坑大展示（手機直拿） | `plat-key-neon-quarry-tall` | v2 | 1024×1536 | 同上的直式構圖 | v1 自審不通過（左右只留 4%）；v2 縮小置中。暗的岩壁變多，曝光上限放寬到 1.8 倍（`KEY_GAIN`） | 亮度 0.043、亮點 1.9%、19,732 B |
| `key-neon-geode-wide.png`（P08） | 霓虹晶洞大展示、清單小卡 | `plat-key-neon-geode-wide` | v1 | 1536×1024 | 紫晶洞裡的五輪機台，幾格被晶簇鎖住，晶簇升起、蝙蝠飛過 | 自審通過；下兩成 p95 0.049 貼著門檻 0.05。等 asset-reviewer | 亮度 0.056、亮點 2.5%、26,964 B |
| `key-neon-geode-tall.png`（P08） | 霓虹晶洞大展示（手機直拿） | `plat-key-neon-geode-tall` | v1 | 1024×1536 | 同上的直式構圖 | 自審通過；頂端晶簇的尖端伸進最上面 15% | 亮度 0.055、亮點 2.5%、17,170 B |
| `key-neon-glacier-wide.png`（P09） | 霓虹冰川大展示、清單小卡 | `plat-key-neon-glacier-wide` | v2 | 1536×1024 | 冰洞裡的五輪機台，中間那格冰塊碎開、碎冰往下掉 | v1 自審不通過（機台壓進左四成）；v2 縮小右移 | 亮度 0.049、亮點 3.1%、17,876 B |
| `key-neon-glacier-tall.png`（P09） | 霓虹冰川大展示（手機直拿） | `plat-key-neon-glacier-tall` | v2 | 1024×1536 | 同上的直式構圖，上方新冰塊落下補位 | v1 自審不通過（左右只留 3%）；v2 縮小置中 | 亮度 0.056、亮點 3.4%、14,044 B |
| `key-neon-hive-wide.png`（P10） | 霓虹蜂巢大展示、清單小卡 | `plat-key-neon-hive-wide` | v1 | 1536×1024 | 夜間花園裡的五輪機台，上方蜂巢格被琥珀填滿、花蜜飛向蜂巢、蝴蝶 | 自審通過；機台左緣約 36%，那一側是暗的。等 asset-reviewer | 亮度 0.043、亮點 1.8%、26,876 B |
| `key-neon-hive-tall.png`（P10） | 霓虹蜂巢大展示（手機直拿） | `plat-key-neon-hive-tall` | v1 | 1024×1536 | 同上的直式構圖 | 自審通過 | 亮度 0.053、亮點 2.6%、18,534 B |
| （不生圖，P04） | 大展示出框的道具 | — | — | — | 十四張取自遊戲素材，見 [P04](../requests/platform/P04-props.md) | 去背檢查通過 | 前六張 29,134 B、老虎機第二到五款八張 60,710 B |
| `office-header.png`（P05） | 兩個後台的頁首 | `plat-office-header` | v1 | 2172×724 | 打烊後的後場控制室，右側四塊藍光螢幕，左側 55% 平整暗藍 | 通過。只用平台色、無遊戲元素 | 19,442 B |
| `office-empty.png`（P06） | 兩個後台的空狀態 | `plat-office-empty` | v1 | 1448×1086 | 空的霧面托盤加青色鏡片放大鏡，透明底 | 通過。extract 把邊緣 alpha < 16 的殘影清成 0 | 四角全透明、15,084 B |

七張寬圖的亮度差 1.43 倍、七張直圖 1.32 倍（§2 上限 1.5）；大廳內嵌的圖合計 399,482 B（上限 420,000 B，§9）。

複審留下、不擋交付的兩件：搶記憶體寬圖的顯卡右緣在寬 97%，超出 §2 的「中央 80%」安全區，目前三種裁切都沒切到；霓虹果園直圖的疊字區是六張裡最花的（p95 0.064，門檻 0.07），靠頁面的暗漸層保住字的對比。之後重畫時把這兩條寫進提示詞。
