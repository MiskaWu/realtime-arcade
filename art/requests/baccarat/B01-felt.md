# B01 絨布三塊（閒、莊、和）

| 欄位 | 內容 |
|---|---|
| 用途 | 三塊押注區的底：閒、莊、和各一塊，`background-size: cover` 鋪滿 |
| 尺寸（輸出） | 512×512 各一（手機押注區約 330×230、桌機約 500×490 邏輯像素，cover 時夠用） |
| 狀態／影格 | 1；壓暗與贏的狀態由 CSS 疊層畫，不另出圖 |
| 透明背景 | 否 |
| 產生方式 | AI 生成一張三塊並排（純黑底、寬間隔），`art/tools/baccarat.py extract` 依亮度切開、往內縮 12 px、取正方形；`build` 把平均色平移到色票 |
| 參考風格 | `art/styles/baccarat/hero.png`（擁有者 2026-12-09 選定的風格稿 A） |
| 提示詞 | art-direction §9 的 B01 列；全文：three square felt swatches in one horizontal row, each about 500 px, separated by wide pure black gaps; navy #1B3A7A, wine-crimson #7A1626, emerald #0F5A3A; fine short-fiber casino felt, very subtle low-contrast mottling; straight top-down, completely flat even lighting, no spotlight, no vignette, no gradient; no text, no logos, no table markings, no borders, no chips, no cards |
| 驗收 | art-direction §10；`baccarat.py check` 的色差與可讀性；`/asset-review` 全過 |
