// 動效的觸發條件（art-direction §6）：由規則書的表推導，不看 table.ts 的寫法。
import { describe, expect, it } from 'vitest';
import type { AreaView, ChipTag } from '../state/view';
import { balanceGlows, chipFlies, draftAmount, draftOf, flyingChip } from './motion';

const area = (...chips: ChipTag[]): AreaView => ({ chips, total: '', look: 'on' });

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
