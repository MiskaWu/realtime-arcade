// 符號圖與每款主題（art-direction §2、§8、§11）：加一款就是加一個素材資料夾與一個主題檔，缺了任何一樣這裡會紅。
// 要檢查的符號一律取自款式清單，不另外抄一份：款式資料改了，這裡跟著改。
import { describe, expect, it } from 'vitest';
import { TITLES } from '../shared/title';
import { hasSymbol, symbolImg } from './symbols';
import orchard from './themes/neon-orchard.css?raw';
import quarry from './themes/neon-quarry.css?raw';
import geode from './themes/neon-geode.css?raw';
import hive from './themes/neon-hive.css?raw';
import { meterOf } from '../shared/meter';

const THEMES: Readonly<Record<string, string>> = {
  'neon-orchard': orchard,
  'neon-quarry': quarry,
  'neon-geode': geode,
  'neon-hive': hive,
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

  for (const t of TITLES) {
    const { id, symbols } = t;
    const css = THEMES[id] ?? '';
    it(`${id}：只在自己的 #app[data-title] 底下，畫面要的顏色與背景都有`, () => {
      expect(css).toContain(`#app[data-title='${id}'] {`);
      for (const v of VARS) expect(css, `${id} ${v}`).toMatch(new RegExp(`\\n  ${v}: `));
    });

    it(`${id}：每個符號都有自己的光暈色`, () => {
      for (const { id: s } of symbols) {
        expect(css, `${id} ${s}`).toMatch(
          new RegExp(`\\[data-s='${s}'\\] \\{\\n  --glow: #[0-9a-f]{6};`),
        );
      }
    });

    // 追加流程的符號要最顯眼：鎖定重轉的觸發符號（art-direction §9 S05）與收集條的收集符號（S07）。
    // 素材審查兩次量到只靠顏色與外形時，它的視覺權重沒有高過其他符號（第五款的花蜜在灰階下比蜜蜂細），
    // 所以主題另外給它大一號的本體與三圈光（比百搭的兩圈多）。
    const key = t.feature?.symbol ?? meterOf(t)?.symbol;
    if (key !== undefined) {
      it(`${id}：追加流程的符號 ${key} 有自己的本體大小與三圈光`, () => {
        const at = css.indexOf(`.c .sym[data-s='${key}'] {`);
        expect(at, '主題要有觸發符號的本體規則').toBeGreaterThanOrEqual(0);
        const rule = css.slice(at, css.indexOf('\n}', at));
        expect(rule).toMatch(/\n {2}width: 9\d%;/);
        expect(rule.match(/drop-shadow\(/g)).toHaveLength(3);
      });
    }
  }
});
