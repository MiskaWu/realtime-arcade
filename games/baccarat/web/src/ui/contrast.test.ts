// 路單圓點的白字對比（RULES.md「UI 門檻」：一般文字 4.5:1；L-821）。畫面上的對比由 L4 的 e2e/ui.spec.ts 用截圖量，
// 但走過的幾局不一定開出三種結果（和很少見）：這裡照樣式表的顏色與高光，三種圓點都算一次。
// 高光是疊在底色上的白，畫在字底下；最亮的地方（漸層的中心）底色是「底色疊上高光」，白字對它要夠。
import { describe, expect, it } from 'vitest';
import css from './style.css?raw';

/** 取出 CSS 裡某個選擇器自己那一塊（選擇器單獨成一個規則時）。 */
function block(selector: string): string {
  const start = css.indexOf(`\n${selector} {`);
  expect(start, `style.css 要有 ${selector} 的規則`).toBeGreaterThanOrEqual(0);
  return css.slice(start, css.indexOf('}', start));
}

function hexOf(name: string): [number, number, number] {
  const m = new RegExp(`--${name}: #([0-9a-f]{6});`, 'i').exec(css);
  expect(m, `style.css 要定義 --${name}`).not.toBeNull();
  const h = m?.[1] ?? '000000';
  return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16)) as [number, number, number];
}

function luminance([r, g, b]: readonly number[]): number {
  const lin = (v = 0) => {
    const c = v / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

describe('路單圓點', () => {
  const dots = block('.dots i');
  const gloss = /rgb\(255 255 255 \/ (\d+)%\)/.exec(dots);
  const alpha = Number(gloss?.[1] ?? NaN) / 100;

  it('字是 16px 粗體以下的一般文字，門檻 4.5:1（不是大字的 3:1）', () => {
    expect(dots).toMatch(/font: 700 16px/);
    expect(alpha, '左上高光是白色疊上去的漸層').toBeGreaterThan(0);
  });

  it.each([
    ['閒', 'dP'],
    ['莊', 'dB'],
    ['和', 'dT'],
  ])('%s：白字對「底色疊上最亮的高光」至少 4.5:1', (_name, cls) => {
    const v = /background-color: var\(--([a-z]+)\);/.exec(block(`.${cls}`))?.[1] ?? '';
    const base = hexOf(v);
    const lit = base.map((c) => alpha * 255 + (1 - alpha) * c);
    const ratio = 1.05 / (luminance(lit) + 0.05);
    expect(ratio).toBeGreaterThanOrEqual(4.5);
  });
});
