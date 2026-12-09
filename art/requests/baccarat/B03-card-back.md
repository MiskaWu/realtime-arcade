# B03 牌背

| 欄位 | 內容 |
|---|---|
| 用途 | 發牌中還沒翻開的牌位、翻牌動畫的前半段 |
| 尺寸（輸出） | 264×370（桌機牌 132×185 的 2 倍） |
| 狀態／影格 | 1 |
| 透明背景 | 是（圓角外透明） |
| 產生方式 | AI 生成單張，`baccarat.py extract` 只取最大的物件（原圖上下各有一個游離小點） |
| 參考風格 | `art/styles/baccarat/hero.png` |
| 提示詞 | art-direction §9 的 B03 列；全文：one single playing card back, portrait 5:7, flat straight-on, centered, rounded corners, transparent background; narrow off-white #F1EDE4 border; deep navy #142A57 field with a fine symmetric low-contrast lattice of thin warm brass #C9A35A lines (small diamonds) and a thin brass inner frame; symmetric top-bottom and left-right; no text, no suits, no logos, no emblems, no faces |
| 驗收 | art-direction §10（含「牌背對稱」）；`/asset-review` 全過 |
