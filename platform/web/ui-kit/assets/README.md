# 平台素材

營運後台（`/ops/`）與 GM 後台（`/gm/`）共用的插圖，方向照 [平台美術規則書](../design/art-direction.md)（「夜場街機廊」的後場）。
由 `art/tools/platformart.py build` 產生，不要手動另存；來源、AI 生成聲明與審查紀錄見 [art/platform/README.md](../../../../art/platform/README.md)。
兩個後台各自整合（各自的前端複製或引用這兩個檔），這裡只放檔案與用法。

| 檔案 | 用在 | 尺寸 | 怎麼放 |
|---|---|---|---|
| `office-header.webp` | 頁首橫幅 | 1920×640（3:1，不透明） | 當頁首的背景：`background: url(office-header.webp) right center / cover no-repeat, #0A0F14;`。左側 55% 是平整的暗藍，標題放左邊；頁首高度 160–240 px 時會被裁成更扁的比例，主體在右側中段不會被切掉 |
| `office-empty.webp` | 「沒有資料」「找不到結果」 | 480×360（4:3，透明） | 放在 `bg.1`（`#111821`）卡片中央，顯示 160×120 到 240×180；說明文字由 HTML 排在圖下方，不畫進圖裡 |

兩張都是裝飾圖：`<img alt="">` 或 CSS 背景，不要放有意義的替代文字。圖示照規則書 §6 用程式畫（SVG），不用生圖。
