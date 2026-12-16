// 符號圖與每款主題（art-direction §2、§8、§11）：加一款就是加一個素材資料夾與一個主題檔，缺了任何一樣這裡會紅。
// 要檢查的符號一律取自款式清單，不另外抄一份：款式資料改了，這裡跟著改。
import { describe, expect, it } from 'vitest';
import { TITLES } from '../shared/title';
import { hasSymbol, symbolImg } from './symbols';
import orchard from './themes/neon-orchard.css?raw';
import quarry from './themes/neon-quarry.css?raw';
import geode from './themes/neon-geode.css?raw';
import glacier from './themes/neon-glacier.css?raw';
import hive from './themes/neon-hive.css?raw';

const THEMES: Readonly<Record<string, string>> = {
  'neon-orchard': orchard,
  'neon-quarry': quarry,
  'neon-geode': geode,
  'neon-glacier': glacier,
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

    // 追加流程的符號要最顯眼（art-direction §9）：鎖定重轉的觸發符號（S05）、收集條的收集符號（S07）、連消的百搭（S09）。
    // 素材審查量到只靠顏色與外形時，它的視覺權重沒有高過其他符號（第五款的花蜜在灰階下比蜜蜂細），
    // 所以主題另外給它大一號的本體與三圈光（比一般百搭的兩圈多）。
    const key =
      t.feature?.kind === 'cascade'
        ? symbols.find((s) => s.kind === 'wild')?.id
        : t.feature?.symbol;
    if (key !== undefined) {
      it(`${id}：追加流程的符號 ${key} 有自己的本體大小與三圈光`, () => {
        const at = css.indexOf(`.c .sym[data-s='${key}'] {`);
        expect(at, '主題要有觸發符號的本體規則').toBeGreaterThanOrEqual(0);
        const rule = css.slice(at, css.indexOf('\n}', at));
        expect(rule).toMatch(/\n {2}width: 9\d%;/);
        expect(rule.match(/drop-shadow\(/g)).toHaveLength(3);
      });
    }

    // 不賠的空白符號（第四款的冰塊）要最不顯眼（art-direction §9 S09、§11）：生成圖是撐滿整格的方框，
    // 渲染後量到的亮度和字牌相當，所以主題把本體縮小一號、降不透明度、只留一圈光。
    for (const { id: s } of symbols.filter(
      (x) => x.kind === 'normal' && x.pays.every((p) => p === 0),
    )) {
      it(`${id}：不賠的 ${s} 本體小一號、半透明、一圈光，框裡填一層淡色（不像空格）`, () => {
        const at = css.indexOf(`.c .sym[data-s='${s}'] {`);
        expect(at, '主題要有不賠符號的本體規則').toBeGreaterThanOrEqual(0);
        const rule = css.slice(at, css.indexOf('\n}', at));
        expect(rule).toMatch(/\n {2}width: [5-7]\d%;/);
        expect(rule).toMatch(/\n {2}opacity: 0\.\d+;/);
        expect(rule.match(/drop-shadow\(/g)).toHaveLength(1);
        // 2026-12-16 介面審查：生成圖是空心方框，掉落時空出來的位子分不出是空的還是冰塊
        expect(rule).toMatch(/\n {2}background: /);
      });
    }
  }
});
