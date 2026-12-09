// L4：版面檢查（docs/handoff/09 §5 的 U2–U4、U15；驗收 B12、B13、C7），檢查本身在 tools/uicheck。
// 每種視窗尺寸檢查大廳與對局中；結果畫面要打完一整局，只在桌機跑一次。
// 已知、這條線不修的違規逐筆列在 KNOWN：其他違規照常擋下；已知的那筆不再出現時也會失敗，提醒從清單拿掉。
// 不用 test.fail 整個標掉（會連新的違規一起放過），也不用 ignore（那是給規則本來就不適用的元件）。
// C7（1P 名牌被庫存面板蓋住）這裡查不到：名牌畫在遊戲畫布裡，uicheck 只看得到網頁元素。
import { expect, test } from '@playwright/test';
import type { Page, TestInfo } from '@playwright/test';
import {
  VIEWPORTS,
  checkUi,
  expectUiClean,
  formatViolations,
  viewportOptions,
} from '@arcade/uicheck';
import type { CheckOptions, RuleId, Violation } from '@arcade/uicheck';
import { Phase, joinGame, openGame, waitPhase, waitResult } from './helpers';

/** 版面規則；聲明另外一組測試。 */
const LAYOUT: readonly RuleId[] = [
  'overlap',
  'occluded',
  'offscreen',
  'touch-target',
  'spacing',
  'font-size',
];
const layout: CheckOptions = {
  rules: LAYOUT,
  // 去同步計數只在除錯模式顯示，不是玩家畫面
  exclude: '[data-testid="desync"]',
};

/** 已知違規：規則、元件（違規訊息裡元件描述的開頭）、為什麼還在、誰修。 */
interface Known {
  readonly rule: RuleId;
  readonly target: string;
  readonly reason: string;
}

const COMMIT_TOO_SMALL: Known = {
  rule: 'touch-target',
  target: 'button.commit',
  reason:
    'HUD 的「承諾」按鈕約 115×32，低於觸控目標 44×44（09 §5 U3、ui-kit screens-and-states）；遊戲要改，待補清單 memory-rush／ui-check（FA 線）',
};

const matches = (v: Violation, k: Known): boolean =>
  v.rule === k.rule && v.target.startsWith(k.target);

/** 檢查版面：KNOWN 以外的違規要是 0，KNOWN 每一筆都要還在。 */
async function expectLayout(
  page: Page,
  testInfo: TestInfo,
  name: string,
  known: readonly Known[],
): Promise<void> {
  const { violations } = await checkUi(page, layout);
  await testInfo.attach(`uicheck-${name}.json`, {
    body: JSON.stringify({ name, violations, known }, null, 2),
    contentType: 'application/json',
  });
  const fresh = violations.filter((v) => !known.some((k) => matches(v, k)));
  const gone = known.filter((k) => !violations.some((v) => matches(v, k)));
  expect(
    fresh,
    `UI 檢查「${name}」有 ${String(fresh.length)} 項不合格：\n${formatViolations(fresh)}`,
  ).toEqual([]);
  expect(
    gone.map((k) => `${k.rule} ${k.target}`),
    `UI 檢查「${name}」：這些已知違規已經不在了，請從 KNOWN 拿掉並更新待補清單`,
  ).toEqual([]);
}

for (const v of VIEWPORTS) {
  test.describe(`版面 ${v.name}`, () => {
    test.use(viewportOptions(v));

    test('大廳', async ({ page }, testInfo) => {
      await openGame(page);
      await expectUiClean(page, testInfo, `lobby@${v.name}`, layout);
    });

    test('對局中', async ({ page }, testInfo) => {
      // eslint-disable-next-line no-restricted-syntax -- 一個尺寸一頁的參數化測試，單頁開局，不是多頁同房
      await joinGame(page, `ui-${v.name}`);
      await waitPhase(page, Phase.Playing, 30_000);
      await expectLayout(page, testInfo, `playing@${v.name}`, [COMMIT_TOO_SMALL]);
    });
  });
}

test.describe('結算畫面', () => {
  test.use(viewportOptions(VIEWPORTS.find((v) => v.name === 'desktop') ?? VIEWPORTS[0]!));

  test('桌機', async ({ page }, testInfo) => {
    test.setTimeout(180_000);
    await joinGame(page, 'ui-result');
    await waitResult(page);
    await page.getByTestId('result').waitFor();
    await expectLayout(page, testInfo, 'result@desktop', [COMMIT_TOO_SMALL]);
  });
});

test.describe('純積分聲明（B13）', () => {
  test('大廳與對局中都有聲明', async ({ page }, testInfo) => {
    test.fail(
      true,
      '對外頁面還沒有純積分聲明：待補清單 memory-rush／points-only-notice（UX 聲明元件、FA 頁面）',
    );
    test.setTimeout(60_000);
    await openGame(page);
    await expectUiClean(page, testInfo, 'notice@lobby', { rules: ['notice'] });
    await joinGame(page, 'ui-notice');
    await waitPhase(page, Phase.Playing, 30_000);
    await expectUiClean(page, testInfo, 'notice@playing', { rules: ['notice'] });
  });
});
