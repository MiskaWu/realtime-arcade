# @arcade/uicheck：版面的機器檢查

各款遊戲的 Playwright（L4）用它檢查每個畫面、每種視窗尺寸的版面（`docs/handoff/09-ui-design.md` §5 的 U2–U4、U15；07 驗收條件 B12、B13）。
它在頁面裡量出元件的外框、中心點最上層是誰、每段字的實際字級，以及「純積分，無儲值、無兌換」聲明，再用純函式判斷。

| 規則           | 查什麼                                                                   | 門檻             |
| -------------- | ------------------------------------------------------------------------ | ---------------- |
| `overlap`      | 兩個元件交疊（祖先與子孫不算；容器與底層畫面不算）                       | 交集寬高都 > 1px |
| `occluded`     | 可互動元件的中心點被別的東西蓋住                                         | 最上層是自己     |
| `offscreen`    | 元件超出視窗                                                             | 0.5px 內算沒超出 |
| `touch-target` | 可互動元件的寬或高不足                                                   | 44×44            |
| `spacing`      | 兩個可互動元件的最近距離不足（交疊的只報重疊）                           | 8px              |
| `font-size`    | 看得見的字，實際字級（計入 transform 縮放）不足                          | 12px             |
| `notice`       | 聲明不存在、看不見、超出畫面、被蓋住（中心點最上層不是它自己）或字級不足 | 同上             |

門檻定義在 `src/limits.ts`（數值同 `platform/web/ui-kit/design/tokens-proposal.md` 的 `size.hit`、`space.2`、`font.minOnPhone`）；符記落成資料檔後改讀那份。
視窗尺寸 `VIEWPORTS` 是 U1 的五種（手機橫向兩種、平板、桌機兩種）。

## 用法

```ts
import { expectUiClean, VIEWPORTS, viewportOptions } from '@arcade/uicheck';

for (const v of VIEWPORTS) {
  test.describe(v.name, () => {
    test.use(viewportOptions(v)); // 手機尺寸同時開啟觸控與行動裝置模擬

    test('大廳', async ({ page }, testInfo) => {
      await page.goto('/');
      await expectUiClean(page, testInfo, `lobby@${v.name}`, {
        exclude: '[data-testid="debug-panel"]', // 整塊不檢查
        ignore: [
          {
            selector: '[data-testid="logo"]',
            rules: ['font-size'],
            reason: '商標字是圖，不是內文',
          },
        ],
      });
    });
  });
}
```

`expectUiClean` 每次都把結果（JSON）附在測試報告上；有違規時再附一張紅框標出位置的截圖，然後丟錯，訊息一行一項：

```text
UI 檢查「result@phoneLandscapeS」有 2 項不合格：
- [notice] p[data-testid=disclaimer]「純積分，無儲值、無兌換」：中心點被 div.scrim 蓋住
- [occluded] button「下注」：中心點被 div.scrim 蓋住
```

只要清單不要丟錯時用 `checkUi(page, opts)`；`rules` 只跑指定的規則（不含 `notice` 時不要求聲明）。
已知、暫時修不了的違規用 Playwright 的 `test.fail()` 標成預期失敗並寫明原因；不要用 `ignore` 藏起來，`ignore` 只給「這條規則本來就不適用」的元件。

| 選項             | 預設                                    | 說明                                                    |
| ---------------- | --------------------------------------- | ------------------------------------------------------- |
| `rules`          | 全部                                    | 只跑這些規則                                            |
| `limits`         | `LIMITS`                                | 覆寫部分門檻（要寫理由；預設值是平台規格）              |
| `include`        | 無                                      | 額外算成可互動元件的選擇器                              |
| `exclude`        | 無                                      | 整塊不檢查的區域                                        |
| `surfaces`       | `canvas`                                | 底層畫面：其他元件疊在上面不算重疊                      |
| `ignore`         | 無                                      | `{ selector, rules, reason }`：這些元件豁免這些規則     |
| `noticeSelector` | `[data-testid="disclaimer"]` 等兩種標記 | 聲明的測試標記                                          |
| `noticeText`     | `純積分，無儲值、無兌換`                | 找不到標記時，比對文字或 `aria-label`（忽略空白）的整句 |

## 收集的範圍

- 元件：帶 `data-testid` 的、原生控制項與 ARIA 互動角色（`INTERACTIVE_SELECTOR`）、`include` 指定的。看不見的（隱藏、透明度 0、1×1 以下）不收。
- 包著其他元件的容器、`surfaces` 指定的底層畫面自動豁免 `overlap`：HUD 疊在遊戲場上是設計。容器蓋住按鈕由 `occluded` 抓。
- 命中檢查暫時把該元素設成可被點到，再問瀏覽器中心點最上層是誰；是自己、自己的子孫，或指向它的 `<label>` 都算沒被蓋。
- 對話框開著時：`inert` 或 `aria-hidden="true"` 子樹裡的元件不收（玩家點不到，算成被蓋住是誤報）；對話框自己的元件照常檢查，字級與聲明照舊。背後的畫面沒標 `inert` 的，照樣報被遮罩蓋住。
- 文字：每個帶字的元素量一次，字級 = 計算後的 `font-size` × 外框與版面尺寸的比例（`transform`、`scale`）。

## 限制

- 不吃點擊（`pointer-events: none`）的遮罩蓋住按鈕時抓不到：瀏覽器的命中測試會略過它。遮罩照慣例會吃點擊，所以實務上少見。
- 畫布裡畫的字與 SVG 的 `viewBox` 縮放不在檢查範圍（U4 的「畫布內文字依縮放換算」要靠各遊戲自己的檢查）。
- 超出視窗以視窗為準：會捲動的頁面（後台）要先捲到要檢查的位置，或把捲動區用 `exclude` 排除後另行檢查。

## 自測

```bash
pnpm -C tools/uicheck exec vitest run       # 規則（純函式）
pnpm -C tools/uicheck exec playwright test  # 在 Chromium 裡擺出各種版面，確認每條規則抓得到、乾淨的版面不誤報
```

`make lint-web`、`make verify-l1`、`make verify-l4` 會連同 `tools/*` 一起跑。
