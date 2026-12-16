# P04 大展示的道具小圖

| 欄位 | 內容 |
|---|---|
| 用途 | 大展示上出框、上下浮動的去背小圖，每款兩張：一張在右上角出框（`--p1`），一張在左緣出框（`--p2`，手機橫拿時不顯示） |
| 尺寸 | 照下表的寬度、高度等比；WebP ≤ 12,000 B |
| 狀態 | 已產生（不生圖，取自各款遊戲自己的素材）；前六張 asset-reviewer 審過，老虎機第二到五款的八張（2026-12-16）等審 |
| 透明背景 | 是：四角全透明、最外圈沒有實心像素 |
| 產生方式 | `platformart.py build` 從遊戲素材縮圖、存 WebP |
| 驗收 | 一眼看得出是哪一款的東西；無文字、無品牌；`platformart.py check` 全過 |

| 檔案 | 哪一款 | 來源 | 寬 |
|---|---|---|---|
| `prop-module.webp` | 搶記憶體（右上） | `art/memory-rush/source/module.png`（記憶體模組） | 200 |
| `prop-memcard.webp` | 搶記憶體（左緣） | `art/memory-rush/source/card.png`（記憶卡） | 96 |
| `prop-chip.webp` | 百家樂（右上） | `games/baccarat/web/src/assets/chip-1000.webp`（金色籌碼） | 112 |
| `prop-chip-red.webp` | 百家樂（左緣） | `games/baccarat/web/src/assets/chip-100.webp`（紅色籌碼） | 96 |
| `prop-cherry.webp` | 霓虹果園（右上） | `games/slots/web/src/assets/neon-orchard/cherry.webp`（櫻桃） | 150 |
| `prop-star.webp` | 霓虹果園（左緣） | `games/slots/web/src/assets/neon-orchard/wild.webp`（百搭星） | 128 |
| `prop-ruby.webp` | 霓虹礦坑（右上） | `games/slots/web/src/assets/neon-quarry/ruby.webp`（紅寶石） | 150 |
| `prop-cart.webp` | 霓虹礦坑（左緣） | `games/slots/web/src/assets/neon-quarry/cart.webp`（礦車） | 128 |
| `prop-cluster.webp` | 霓虹晶洞（右上） | `games/slots/web/src/assets/neon-geode/cluster.webp`（晶簇） | 150 |
| `prop-bat.webp` | 霓虹晶洞（左緣） | `games/slots/web/src/assets/neon-geode/bat.webp`（蝙蝠） | 128 |
| `prop-penguin.webp` | 霓虹冰川（右上） | `games/slots/web/src/assets/neon-glacier/penguin.webp`（企鵝） | 150 |
| `prop-flake.webp` | 霓虹冰川（左緣） | `games/slots/web/src/assets/neon-glacier/flake.webp`（雪花） | 128 |
| `prop-butterfly.webp` | 霓虹蜂巢（右上） | `games/slots/web/src/assets/neon-hive/butterfly.webp`（蝴蝶） | 150 |
| `prop-nectar.webp` | 霓虹蜂巢（左緣） | `games/slots/web/src/assets/neon-hive/nectar.webp`（花蜜） | 128 |

百家樂原本左緣用牌背，素材審查指出牌背的花紋和主視覺裡的牌對不上，改成第二種籌碼。新的一款上大廳時從它自己的素材挑兩張去背圖，加進 `platformart.py` 的 `PROPS` 與 `web-lobby/catalog.json` 那一筆的 `props`。
