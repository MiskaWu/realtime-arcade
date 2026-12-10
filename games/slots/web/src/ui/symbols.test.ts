// 符號圖與每款主題（art-direction §2、§8、§11）：加一款就是加一個素材資料夾與一個主題檔，缺了任何一樣這裡會紅。
import { describe, expect, it } from 'vitest';
import { TITLES } from '../shared/title';
import { hasSymbol, symbolImg } from './symbols';
import orchard from './themes/neon-orchard.css?raw';
import quarry from './themes/neon-quarry.css?raw';

/** 第二款的符號（spec/titles/neon-quarry.md §2）；它的呈現資料還沒進款式清單，先照規格列。 */
const QUARRY = [
  'WILD',
  'CART',
  'DIAMOND',
  'RUBY',
  'EMERALD',
  'SAPPHIRE',
  'ACE',
  'KING',
  'QUEEN',
  'JACK',
];
const ORCHARD = ['WILD', 'SEVEN', 'BELL', 'MELON', 'GRAPE', 'PLUM', 'LEMON', 'CHERRY'];

const THEMES: Readonly<Record<string, { css: string; symbols: readonly string[] }>> = {
  'neon-orchard': { css: orchard, symbols: ORCHARD },
  'neon-quarry': { css: quarry, symbols: QUARRY },
};

/** 畫面要的每款顏色與背景（art-direction §2 的「每款」）。 */
const VARS = [
  '--wall',
  '--bg-img',
  '--frame-outer',
  '--frame-inner',
  '--spin',
  '--spin-rim',
  '--spin-ink',
  '--win',
];

describe('符號圖', () => {
  it('款式清單裡每一款的每個符號都有圖', () => {
    for (const t of TITLES) {
      for (const s of t.symbols) expect(hasSymbol(t.id, s.id), `${t.id} ${s.id}`).toBe(true);
    }
  });

  it('第二款的十個符號都有圖', () => {
    for (const id of QUARRY) expect(hasSymbol('neon-quarry', id), id).toBe(true);
  });

  it('不認得的款式、不認得的符號、背景圖都不算符號', () => {
    expect(hasSymbol('neon-orchard', 'NOPE')).toBe(false);
    expect(hasSymbol('nope', 'WILD')).toBe(false);
    expect(hasSymbol('neon-orchard', 'BG')).toBe(false);
    expect(hasSymbol('neon-quarry', 'BG-FREE')).toBe(false);
  });

  it('是裝飾圖：讀屏不念，帶符號 id 給主題畫光暈', () => {
    const html = symbolImg('neon-orchard', 'WILD');
    expect(html).toMatch(
      /^<img class="sym" src="[^"]*neon-orchard\/wild\.webp[^"]*" alt="" data-s="WILD"/,
    );
  });

  it('符號 id 不分大小寫：圖和光暈都用大寫的那一個，送來 Wild 也有圖有光暈', () => {
    expect(hasSymbol('neon-orchard', 'Wild')).toBe(true);
    expect(symbolImg('neon-orchard', 'Wild')).toMatch(
      /neon-orchard\/wild\.webp[^"]*" alt="" data-s="WILD"/,
    );
  });
});

describe('每款主題', () => {
  it('款式清單裡每一款都有主題檔', () => {
    for (const t of TITLES) expect(Object.keys(THEMES), t.id).toContain(t.id);
  });

  for (const [id, { css, symbols }] of Object.entries(THEMES)) {
    it(`${id}：只在自己的 #app[data-title] 底下，畫面要的顏色與背景都有`, () => {
      expect(css).toContain(`#app[data-title='${id}'] {`);
      for (const v of VARS) expect(css, `${id} ${v}`).toMatch(new RegExp(`\\n  ${v}: `));
    });

    it(`${id}：每個符號都有自己的光暈色`, () => {
      for (const s of symbols) {
        expect(css, `${id} ${s}`).toMatch(
          new RegExp(`\\[data-s='${s}'\\] \\{\\n  --glow: #[0-9a-f]{6};`),
        );
      }
    });
  }
});
