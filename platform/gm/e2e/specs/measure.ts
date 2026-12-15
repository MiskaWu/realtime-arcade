// 版面量測：字對實際背景的對比、整頁有沒有左右捲動。
import type { Page } from '@playwright/test';
import type { Gm } from './gm';

export interface Contrast {
  count: number;
  min: number;
  bad: string[];
}

/**
 * 量頁面上每一段看得到的字和它實際背景的對比：半透明的底一層層疊到第一個不透明的底為止。
 * 一般字 4.5:1，大字（24px 以上，或 18.66px 以上且粗體）3:1。scope 給了時只量那一塊（抽屜開著時只量抽屜）。
 * 不算背景圖與漸層（頁首的光暈）：工作台的字都在卡片或實心底上。
 */
export const contrast = (page: Page, scope = 'body'): Promise<Contrast> =>
  page.evaluate((scope) => {
    interface Rgba {
      r: number;
      g: number;
      b: number;
      a: number;
    }
    const parse = (s: string): Rgba | null => {
      const m = /rgba?\(([^)]+)\)/.exec(s);
      if (!m?.[1]) {
        return null;
      }
      const p = m[1]
        .split(/[\s,/]+/)
        .filter(Boolean)
        .map(Number);
      return { r: p[0] ?? 0, g: p[1] ?? 0, b: p[2] ?? 0, a: p[3] ?? 1 };
    };
    const lin = (c: number): number => {
      const v = c / 255;
      return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
    };
    const lum = (c: Rgba): number => 0.2126 * lin(c.r) + 0.7152 * lin(c.g) + 0.0722 * lin(c.b);
    const over = (top: Rgba, bottom: Rgba): Rgba => ({
      r: top.r * top.a + bottom.r * (1 - top.a),
      g: top.g * top.a + bottom.g * (1 - top.a),
      b: top.b * top.a + bottom.b * (1 - top.a),
      a: 1,
    });
    const root = parse(getComputedStyle(document.documentElement).backgroundColor) ?? {
      r: 255,
      g: 255,
      b: 255,
      a: 1,
    };
    const bgOf = (el: Element): Rgba => {
      const layers: Rgba[] = [];
      for (let e: Element | null = el; e; e = e.parentElement) {
        const c = parse(getComputedStyle(e).backgroundColor);
        if (c && c.a > 0) {
          layers.push(c);
          if (c.a >= 1) {
            break;
          }
        }
      }
      let base = root;
      for (let i = layers.length - 1; i >= 0; i--) {
        base = over(layers[i]!, base);
      }
      return base;
    };
    const area = document.querySelector(scope);
    if (!area) {
      throw new Error('找不到 ' + scope);
    }
    const bad: string[] = [];
    let min = 99;
    let count = 0;
    const walker = document.createTreeWalker(area, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const text = (n.textContent ?? '').trim();
      const el = n.parentElement;
      if (!text || !el?.checkVisibility({ opacityProperty: true, visibilityProperty: true })) {
        continue;
      }
      if (el.closest('template, noscript, option')) {
        continue;
      }
      const st = getComputedStyle(el);
      const bg = bgOf(el);
      const fg = over(parse(st.color) ?? { r: 0, g: 0, b: 0, a: 1 }, bg);
      const l1 = lum(fg);
      const l2 = lum(bg);
      const ratio = (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
      const size = parseFloat(st.fontSize);
      const large = size >= 24 || (size >= 18.66 && Number(st.fontWeight) >= 700);
      count++;
      min = Math.min(min, ratio);
      if (ratio < (large ? 3 : 4.5)) {
        bad.push(`${text.slice(0, 24)}（${ratio.toFixed(2)}，${String(size)}px，${st.color}）`);
      }
    }
    return { count, min: Number(min.toFixed(2)), bad };
  }, scope);

/** 整頁要不要左右捲才看得完。 */
export const sideways = (page: Page): Promise<boolean> =>
  page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);

/**
 * 示範資料：直接調整、成為申請後核准、駁回、被拒，最後留兩筆待決申請。
 * 用了三次登入、十三次寫入：每個測試自己的服務每分鐘收 10 次登入、30 次寫入，夠用。
 */
export const seedDemo = async (gm: Gm): Promise<void> => {
  const ops = await gm.login('ops');
  const sup = await gm.login('sup');
  const apv = await gm.login('apv2');
  await gm.adjust(ops, 'p-7f3a2c', 500, '活動補償');
  await gm.adjust(sup, 'p-7f3a2c', 300, '客訴補償');
  const big = await gm.adjust(ops, 'p-7f3a2c', 12000, '開站禮包');
  await gm.decide(apv, 'approve', big.request, '已確認名單');
  const mid = await gm.adjust(sup, 'p-7f3a2c', 2000, '連線中斷補償');
  await gm.decide(apv, 'approve', mid.request, '已對過斷線紀錄');
  await gm.adjust(ops, 'p-11c0de', -200, '誤發更正');
  const rej = await gm.adjust(sup, 'p-55aa01', 5000, '活動獎勵');
  await gm.decide(apv, 'reject', rej.request, '金額太大，請附活動名單再提');
  await gm.adjust(ops, 'p-7f3a2c', 3000, '週年活動補發');
  await gm.adjust(sup, 'p-11c0de', 1500, '重複扣款退回');
};
