// 對外的檢查函式：在頁面裡收集快照、套用規則、不合格時附上標記過的截圖。
import type { Page, TestInfo } from '@playwright/test';
import { collectMain } from './collect';
import { LIMITS, NOTICE_SELECTOR, NOTICE_TEXT } from './limits';
import type { Limits, Viewport } from './limits';
import { evaluate, RULE_IDS } from './rules';
import type { RuleId, Snapshot, Violation } from './rules';

/** 一定算可互動的元素（ARIA 的互動角色與原生控制項）。 */
export const INTERACTIVE_SELECTOR = [
  'button',
  'a[href]',
  'input:not([type="hidden"])',
  'select',
  'textarea',
  'summary',
  '[role="button"]',
  '[role="link"]',
  '[role="tab"]',
  '[role="checkbox"]',
  '[role="radio"]',
  '[role="switch"]',
  '[role="menuitem"]',
  '[role="option"]',
  '[role="slider"]',
  '[tabindex]:not([tabindex="-1"])',
].join(', ');

/** 某些元件豁免某些規則；理由會寫進報告。 */
export interface IgnoreRule {
  readonly selector: string;
  readonly rules: readonly RuleId[];
  readonly reason: string;
}

export interface CheckOptions {
  /** 只跑這些規則（預設全部）。不含 notice 時不要求聲明。 */
  readonly rules?: readonly RuleId[];
  readonly limits?: Partial<Limits>;
  /** 額外算成可互動元件的選擇器。 */
  readonly include?: string;
  /** 整塊不檢查的區域。 */
  readonly exclude?: string;
  /** 底層畫面（預設 canvas）：其他元件疊在上面不算重疊。 */
  readonly surfaces?: string;
  readonly ignore?: readonly IgnoreRule[];
  readonly noticeSelector?: string;
  readonly noticeText?: string;
}

export interface CheckResult {
  readonly snapshot: Snapshot;
  readonly violations: readonly Violation[];
}

/** 量目前畫面，回傳違規清單（不丟錯）。 */
export async function checkUi(page: Page, opts: CheckOptions = {}): Promise<CheckResult> {
  const rules = opts.rules ?? RULE_IDS;
  const snapshot = await page.evaluate(collectMain, {
    interactive: INTERACTIVE_SELECTOR,
    include: opts.include ?? '',
    exclude: opts.exclude ?? '',
    surfaces: opts.surfaces ?? 'canvas',
    ignore: (opts.ignore ?? []).map((i) => ({ selector: i.selector, rules: i.rules })),
    noticeSelector: opts.noticeSelector ?? NOTICE_SELECTOR,
    noticeText: opts.noticeText ?? NOTICE_TEXT,
  });
  const limits: Limits = { ...LIMITS, ...opts.limits };
  const violations = evaluate(snapshot, limits, { requireNotice: rules.includes('notice') }).filter(
    (v) => rules.includes(v.rule),
  );
  return { snapshot, violations };
}

/** 一行一項，給錯誤訊息與報告用。 */
export function formatViolations(vs: readonly Violation[]): string {
  return vs
    .map(
      (v) =>
        `- [${v.rule}] ${v.target}${v.other === undefined ? '' : ` ↔ ${v.other}`}：${v.detail}`,
    )
    .join('\n');
}

/** 在違規的外框畫上紅框後截圖，再把標記拿掉。型別寫 Uint8Array：寫 Buffer 的話，遊戲用自己的 tsconfig 編譯時找不到（L-1000）。 */
async function highlight(page: Page, vs: readonly Violation[]): Promise<Uint8Array> {
  const marks = vs.map((v) => ({ ...v.rect, rule: v.rule }));
  await page.evaluate((list) => {
    const root = document.createElement('div');
    root.id = '__uicheck_marks__';
    root.style.cssText = 'position:fixed;inset:0;pointer-events:none;z-index:2147483647';
    for (const m of list) {
      const d = document.createElement('div');
      d.style.cssText = `position:fixed;left:${String(m.x)}px;top:${String(m.y)}px;width:${String(m.w)}px;height:${String(m.h)}px;outline:2px solid #ff2d55;background:rgba(255,45,85,.12);font:600 11px/1 sans-serif;color:#ff2d55`;
      d.textContent = m.rule;
      root.append(d);
    }
    document.body.append(root);
  }, marks);
  const png = await page.screenshot();
  await page.evaluate(() => {
    document.getElementById('__uicheck_marks__')?.remove();
  });
  return png;
}

/**
 * 檢查目前畫面，把結果附在測試報告上；有違規就丟錯（訊息列出每一項）。
 * name 用來區分同一個測試裡的多次檢查（例如 `lobby@phoneLandscapeS`）。
 */
export async function expectUiClean(
  page: Page,
  testInfo: TestInfo,
  name: string,
  opts: CheckOptions = {},
): Promise<CheckResult> {
  const result = await checkUi(page, opts);
  const report = { name, violations: result.violations, ignore: opts.ignore ?? [] };
  await testInfo.attach(`uicheck-${name}.json`, {
    body: JSON.stringify(report, null, 2),
    contentType: 'application/json',
  });
  if (result.violations.length > 0) {
    await testInfo.attach(`uicheck-${name}.png`, {
      body: await highlight(page, result.violations),
      contentType: 'image/png',
    });
    throw new Error(
      `UI 檢查「${name}」有 ${String(result.violations.length)} 項不合格：\n${formatViolations(result.violations)}`,
    );
  }
  return result;
}

/** 這個視窗尺寸對應的 Playwright 情境設定（給 test.use 或 browser.newContext）。 */
export function viewportOptions(v: Viewport): {
  viewport: { width: number; height: number };
  hasTouch: boolean;
  isMobile: boolean;
} {
  return { viewport: { width: v.width, height: v.height }, hasTouch: v.phone, isMobile: v.phone };
}
