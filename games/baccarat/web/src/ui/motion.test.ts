// 動效的觸發條件（art-direction §6）：由規則書的表推導，不看 table.ts 的寫法。
import { describe, expect, it } from 'vitest';
import type { Step } from '../state/show';
import type { AreaView, ChipTag, View } from '../state/view';
import {
  balanceGlows,
  beadDrops,
  chipFlies,
  draftAmount,
  draftOf,
  flightsFor,
  flyingChip,
  squeezeShown,
  stopBanner,
} from './motion';
import css from './style.css?raw';

const area = (...chips: ChipTag[]): AreaView => ({
  chips,
  total: '',
  look: 'on',
  stake: 0,
  back: 0,
});

describe('chipFlies：還沒確認的注的金額變大才飛', () => {
  const cases: readonly [string, number, AreaView, boolean][] = [
    ['第一次點押注區', 0, area({ kind: 'draft', text: '押 100' }), true],
    ['再點一次，金額變大', 100, area({ kind: 'draft', text: '押 200' }), true],
    [
      '已押過再加押',
      0,
      area({ kind: 'placed', text: '500' }, { kind: 'draft', text: '加押 100' }),
      true,
    ],
    ['千位有逗號', 500, area({ kind: 'draft', text: '押 1,500' }), true],
    ['重畫同一個畫面（每 100 毫秒一次）', 100, area({ kind: 'draft', text: '押 100' }), false],
    ['字首從「加押」變回「押」，金額沒變', 100, area({ kind: 'draft', text: '押 100' }), false],
    ['金額變少', 200, area({ kind: 'draft', text: '押 100' }), false],
    ['按清除，草稿不見', 100, area(), false],
    ['按確認，草稿變成送出中', 100, area({ kind: 'sending', text: '100 送出中' }), false],
    ['被接受', 0, area({ kind: 'placed', text: '100' }), false],
    ['結果出來', 0, area({ kind: 'won', text: '拿回 200（含本金）' }), false],
  ];
  it.each(cases)('%s', (_, before, now, want) => {
    expect(chipFlies(before, now)).toBe(want);
  });
});

describe('draftAmount：草稿那張籤的金額，沒有就是 0', () => {
  it.each([
    ['押 100', 100],
    ['加押 1,000', 1000],
    ['', 0],
  ] as const)('%s', (text, want) => {
    const a = text === '' ? area() : area({ kind: 'draft', text });
    expect(draftAmount(a)).toBe(want);
  });
});

describe('flyingChip：飛的那枚籌碼是「不超過這次加的金額」裡最大的面額', () => {
  const denoms = [20, 100, 500, 1000] as const;
  it.each([
    ['點押注區，加的就是選中的面額', 100, 100],
    ['押上局，上局這一區押了 500', 500, 500],
    ['押上局，上局押了 120', 120, 100],
    ['押上局，上局押了 2,600', 2600, 1000],
    ['比最小面額還少（不會發生，退回最小的）', 10, 20],
  ] as const)('%s', (_, delta, want) => {
    expect(flyingChip(delta, denoms)).toBe(want);
  });
});

describe('draftOf', () => {
  it('取出草稿那一張籤的字，沒有就是空字串', () => {
    expect(
      draftOf(area({ kind: 'placed', text: '500' }, { kind: 'draft', text: '加押 100' })),
    ).toBe('加押 100');
    expect(draftOf(area({ kind: 'placed', text: '500' }))).toBe('');
  });
});

describe('balanceGlows：這局贏了而且積分變了才閃', () => {
  const cases: readonly [string, string, string, boolean, boolean][] = [
    ['贏了，積分增加', '9,400', '10,350', true, true],
    ['贏了，但這次重畫積分沒變', '10,350', '10,350', true, false],
    ['第一次畫（還沒有上一次）', '', '10,350', true, false],
    ['輸了，積分不變', '9,400', '9,400', false, false],
    ['重新領積分：積分變了但不是這局贏的', '0', '10,000', false, false],
    ['下注扣款：積分變少', '10,000', '9,900', false, false],
  ];
  it.each(cases)('%s', (_, before, after, up, want) => {
    expect(balanceGlows(before, after, up)).toBe(want);
  });
});

// ── 一局的演出（art-direction §6、§6.1）

type Areas = Pick<View, 'winner' | 'areas'>;
const table = (
  winner: View['winner'],
  stake: [number, number, number],
  back: [number, number, number],
): Areas => {
  const a = (i: 0 | 1 | 2): AreaView => ({
    chips: [],
    total: '',
    look: 'on',
    stake: stake[i],
    back: back[i],
  });
  return { winner, areas: { P: a(0), T: a(1), B: a(2) } };
};

describe('flightsFor：結果演出換步時飛哪幾枚籌碼', () => {
  const pWin = table('P', [600, 0, 1_000], [200, 0, 0]);
  const tie = table('T', [600, 100, 1_000], [100, 0, 0]);
  const cases: readonly [string, Step, Step, Areas, unknown[]][] = [
    [
      '收：輸的、有人押的區各一枚飛向莊家',
      'win',
      'collect',
      pWin,
      [{ from: 'B', to: 'dealer', chip: 1_000 }],
    ],
    ['派：莊家飛一枚到勝方區', 'collect', 'payout', pWin, [{ from: 'dealer', to: 'P', chip: 500 }]],
    ['飛向玩家：自己有拿回的區', 'payout', 'home', pWin, [{ from: 'P', to: 'balance', chip: 100 }]],
    ['和局：閒、莊退回，不收', 'win', 'collect', tie, []],
    ['和局：派給和', 'collect', 'payout', tie, [{ from: 'dealer', to: 'T', chip: 100 }]],
    [
      '和局：退回的本金也飛回積分',
      'payout',
      'home',
      tie,
      [{ from: 'P', to: 'balance', chip: 100 }],
    ],
    ['沒換步', 'collect', 'collect', pWin, []],
    ['略過：直接跳到最後', 'win', 'done', pWin, []],
    ['勝方區沒人押：不派', 'collect', 'payout', table('P', [0, 0, 100], [0, 0, 0]), []],
  ];
  it.each(cases)('%s', (_, before, after, v, want) => {
    expect(flightsFor(before, after, v, false)).toEqual(want);
  });

  it('減少動態：一枚都不飛', () => {
    for (const [before, after] of [
      ['win', 'collect'],
      ['collect', 'payout'],
      ['payout', 'home'],
    ] as const) {
      expect(flightsFor(before, after, pWin, true)).toEqual([]);
    }
  });
});

describe('stopBanner：倒數中變成已截止才浮出「停止下注」', () => {
  it.each([
    ['倒數結束', true, false, 'closing', true],
    ['重連進來就是已截止（上一次沒在倒數）', false, false, 'closing', false],
    ['還在倒數', true, true, 'open', false],
    ['網路不穩暫停下注（還沒截止）', true, false, 'open', false],
  ] as const)('%s', (_, was, counting, phase, want) => {
    expect(stopBanner(was, { counting, phase })).toBe(want);
  });
});

describe('beadDrops：路單最新一顆在「籌碼到了」那一步落下', () => {
  it.each([
    ['home → land', 'home', 'land', true],
    ['同一步重畫', 'land', 'land', false],
    ['略過：直接跳到最後', 'collect', 'done', false],
    ['重連進來就是最後', 'none', 'done', false],
  ] as const)('%s', (_, before, after, want) => {
    expect(beadDrops(before, after)).toBe(want);
  });
});

describe('squeezeShown：瞇牌掀開的比例；減少動態時三段', () => {
  it.each([
    [0.5, false, 0.5],
    [0, true, 0],
    [0.33, true, 0],
    [0.34, true, 1 / 3],
    [0.67, true, 2 / 3],
    [1, true, 1],
    [1.4, false, 1],
  ] as const)('%d（減少動態 %s）', (p, still, want) => {
    expect(squeezeShown(p, still)).toBeCloseTo(want, 6);
  });
});

it('勝方區的亮起只播一次，不閃（莊的紅區也一樣）', () => {
  const rules = [...css.matchAll(/([^{}]*data-mood='win'[^{}]*)\{([^}]*)\}/g)];
  expect(rules.length).toBeGreaterThan(0);
  for (const [, , body] of rules) {
    const anim = /animation\s*:([^;]*)/.exec(body ?? '')?.[1] ?? '';
    expect(anim, anim).not.toMatch(/infinite|\s[2-9]\d*(\s|$)/);
  }
});
