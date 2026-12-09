// 規則的單元測試：用假的外框快照驗每條規則抓得到、也不誤判（README「規則」）。
import { describe, expect, test } from 'vitest';
import { LIMITS } from './limits';
import { evaluate, type Box, type Snapshot } from './rules';

let nextId = 1;
function box(
  label: string,
  x: number,
  y: number,
  w: number,
  h: number,
  extra: Partial<Box> = {},
): Box {
  return {
    id: nextId++,
    label,
    rect: { x, y, w, h },
    interactive: false,
    ancestors: [],
    hit: 'self',
    ignore: [],
    ...extra,
  };
}
const btn = (label: string, x: number, y: number, w = 48, h = 48, extra: Partial<Box> = {}): Box =>
  box(label, x, y, w, h, { interactive: true, ...extra });

const goodNotice = {
  label: 'div[data-testid=disclaimer]',
  rect: { x: 10, y: 360, w: 200, h: 20 },
  visible: true,
  hit: 'self',
  fontPx: 12,
};

function snap(boxes: Box[], extra: Partial<Snapshot> = {}): Snapshot {
  return { viewport: { width: 844, height: 390 }, boxes, texts: [], notice: goodNotice, ...extra };
}
const rulesOf = (s: Snapshot): string[] => evaluate(s, LIMITS).map((v) => v.rule);

describe('乾淨的畫面', () => {
  test('沒有任何違規', () => {
    const hud = box('hud', 0, 0, 844, 390);
    const inHud = { ancestors: [hud.id] };
    const s = snap([hud, btn('a', 0, 0, 48, 48, inHud), btn('b', 100, 0, 48, 48, inHud)], {
      texts: [{ label: 'span', fontPx: 14, rect: { x: 0, y: 0, w: 10, h: 14 } }],
    });
    expect(evaluate(s, LIMITS)).toEqual([]);
  });
});

describe('overlap（U2：帶測試標記或可互動的元件兩兩不重疊）', () => {
  test('兩個名牌交疊 10×10：違規，訊息寫出兩個元件', () => {
    const v = evaluate(snap([box('p1', 0, 300, 100, 40), box('inv', 90, 330, 100, 40)]), LIMITS);
    expect(v.map((x) => x.rule)).toEqual(['overlap']);
    expect(v[0]?.target).toBe('p1');
    expect(v[0]?.other).toBe('inv');
    expect(v[0]?.detail).toContain('10×10');
  });

  test('祖先與子孫不算重疊', () => {
    const root = box('hud', 0, 0, 844, 390);
    expect(rulesOf(snap([root, box('chips', 10, 10, 60, 20, { ancestors: [root.id] })]))).toEqual(
      [],
    );
  });

  test('只碰到邊（交集 ≤ 1 px）不算', () => {
    expect(rulesOf(snap([box('a', 0, 0, 100, 40), box('b', 99.5, 0, 100, 40)]))).toEqual([]);
  });
});

describe('occluded（U2：互動元件與聲明的中心點取到的是自己）', () => {
  test('按鈕被遮罩蓋住：違規，寫出蓋住它的元素', () => {
    const v = evaluate(snap([btn('start', 10, 10, 48, 48, { hit: 'div.scrim' })]), LIMITS);
    expect(v.map((x) => x.rule)).toEqual(['occluded']);
    expect(v[0]?.detail).toContain('div.scrim');
  });

  test('不可互動的元件被蓋住不歸這條管（交給 overlap）', () => {
    expect(rulesOf(snap([box('label', 10, 10, 48, 48, { hit: 'div.scrim' })]))).toEqual([]);
  });
});

describe('offscreen（U2：不超出畫面）', () => {
  test('右邊超出 20 px', () => {
    const v = evaluate(snap([box('panel', 800, 10, 64, 40)]), LIMITS);
    expect(v.map((x) => x.rule)).toEqual(['offscreen']);
    expect(v[0]?.detail).toContain('右');
  });
});

describe('touch-target（U3：觸控目標不小於 44×44）', () => {
  test('40×44 的按鈕違規、44×44 通過', () => {
    expect(rulesOf(snap([btn('small', 0, 0, 40, 44)]))).toEqual(['touch-target']);
    expect(rulesOf(snap([btn('ok', 0, 0, 44, 44)]))).toEqual([]);
  });
});

describe('spacing（兩個互動元件的間距不小於 8）', () => {
  test('並排相距 6 px 違規、8 px 通過', () => {
    expect(rulesOf(snap([btn('a', 0, 0), btn('b', 54, 0)]))).toEqual(['spacing']);
    expect(rulesOf(snap([btn('a', 0, 0), btn('b', 56, 0)]))).toEqual([]);
  });

  test('斜對角用兩個方向的距離（6×6 → 8.49 通過）', () => {
    expect(rulesOf(snap([btn('a', 0, 0), btn('b', 54, 54)]))).toEqual([]);
  });

  test('重疊的兩個互動元件只報 overlap，不重複報 spacing', () => {
    expect(rulesOf(snap([btn('a', 0, 0), btn('b', 20, 0)]))).toEqual(['overlap']);
  });
});

describe('font-size（U4：文字不小於 12 px）', () => {
  test('11 px 的字違規', () => {
    const s = snap([], {
      texts: [{ label: 'span.tiny', fontPx: 11, rect: { x: 0, y: 0, w: 10, h: 11 } }],
    });
    const v = evaluate(s, LIMITS);
    expect(v.map((x) => x.rule)).toEqual(['font-size']);
    expect(v[0]?.detail).toContain('11');
  });
});

describe('notice（B13、U15：純積分聲明存在、看得到、沒被蓋住）', () => {
  test('找不到聲明', () => {
    expect(rulesOf(snap([], { notice: null }))).toEqual(['notice']);
  });

  test('被遮罩蓋住（中心點取到的是遮罩）', () => {
    const v = evaluate(snap([], { notice: { ...goodNotice, hit: 'div.scrim' } }), LIMITS);
    expect(v.map((x) => x.rule)).toEqual(['notice']);
    expect(v[0]?.detail).toContain('div.scrim');
  });

  test('看不見、超出畫面、字太小各自違規', () => {
    expect(rulesOf(snap([], { notice: { ...goodNotice, visible: false } }))).toEqual(['notice']);
    expect(
      rulesOf(snap([], { notice: { ...goodNotice, rect: { x: 10, y: 400, w: 200, h: 20 } } })),
    ).toEqual(['notice']);
    expect(rulesOf(snap([], { notice: { ...goodNotice, fontPx: 10 } }))).toEqual(['notice']);
  });

  test('不要求聲明的畫面可以關掉這條', () => {
    expect(evaluate(snap([], { notice: null }), LIMITS, { requireNotice: false })).toEqual([]);
  });
});

describe('ignore（逐元件、逐規則豁免，附理由）', () => {
  test('被豁免的規則不報，其他規則照報', () => {
    const s = snap([
      btn('small', 0, 0, 40, 40, { ignore: ['touch-target'] }),
      box('wide', 830, 0, 40, 40),
    ]);
    expect(rulesOf(s)).toEqual(['offscreen']);
  });
});
