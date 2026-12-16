// 收集條的贏分標籤與提示行（game-rules §12.7）：付出照常進標準的贏分欄，兩筆相加等於大字。
// 數字來自 neon-hive §10.1：第 37 局路數 40、蜂巢付出 536、入帳 576。
import { describe, expect, it } from 'vitest';
import type { Round, RoundMeter } from '../shared/domain';
import { NEON_HIVE } from '../shared/titles/neon-hive';
import { NEON_ORCHARD } from '../shared/titles/neon-orchard';
import { hiveEndText, hiveFacts, hiveLabel } from './hiveCopy';

const M = (cells: number, banked: number) => ({ cells, banked, lastRoundId: '' });
const round = (totalWin: number, meter: RoundMeter): Round => ({
  roundId: 'r37',
  titleId: 'neon-hive',
  versionId: 'rtp96',
  versionHash: 'h',
  rulesVersion: 1,
  lineBet: 5,
  totalBet: 125,
  commit: 'c',
  clientSeed: 's',
  nonce: 37,
  stops: [9, 27, 12, 21, 14],
  window: [],
  wins: [],
  totalWin,
  balanceBefore: 5000,
  balanceAfter: 5000 - 125 + totalWin,
  timeMs: 0,
  values: [],
  subs: [],
  meter,
});

const full = { before: M(18, 496), after: M(0, 0), drops: 1, paid: 536 };

describe('贏分標籤', () => {
  it('滿格那一局也有路數贏分：贏分（含蜂巢 y），兩筆相加等於大字', () => {
    expect(hiveLabel(round(576, full))).toBe('贏分（含蜂巢 536）');
  });

  it('只有蜂巢付出：蜂巢 y', () => {
    expect(hiveLabel(round(536, full))).toBe('蜂巢 536');
  });

  it('沒滿格的局用一般的標籤', () => {
    expect(
      hiveLabel(round(40, { before: M(17, 456), after: M(18, 496), drops: 1, paid: 0 })),
    ).toBeNull();
  });

  it('千分位', () => {
    expect(hiveLabel(round(1536, { ...full, paid: 1496 }))).toBe('贏分（含蜂巢 1,496）');
  });
});

describe('提示行', () => {
  it('滿格：蜂巢滿 · 付出 y', () => {
    expect(hiveEndText(round(576, full))).toBe('蜂巢滿 · 付出 536');
  });

  it('沒滿格是空的（照一般的局寫）', () => {
    expect(hiveEndText(round(0, { before: M(4, 32), after: M(6, 48), drops: 2, paid: 0 }))).toBe(
      '',
    );
  });
});

// 紀錄頁展開一局（§9.4、驗收 H10）：判獎贏分之後寫花蜜與存入，滿格時再寫付出，以及局前與局後。
describe('紀錄頁的收集條', () => {
  it('滿格那一局：花蜜 1 顆存入 40（線注 5 × 8），蜂巢滿付出 536，局前 18 格到局後 0 格', () => {
    expect(hiveFacts(NEON_HIVE, round(576, full))).toEqual([
      ['花蜜', '花蜜 1 顆，存入 40'],
      ['蜂巢滿', '蜂巢滿 · 付出 536'],
      ['蜂巢', '局前 18 格・存了 496，局後 0 格・存了 0'],
    ]);
  });

  it('沒滿格：沒有付出那一行；沒有花蜜也照寫 0 顆，局前等於局後', () => {
    const none = { before: M(7, 56), after: M(7, 56), drops: 0, paid: 0 };
    expect(hiveFacts(NEON_HIVE, round(0, none))).toEqual([
      ['花蜜', '花蜜 0 顆，存入 0'],
      ['蜂巢', '局前 7 格・存了 56，局後 7 格・存了 56'],
    ]);
  });

  it('沒有收集條的款式或局：空的', () => {
    expect(hiveFacts(NEON_ORCHARD, round(576, full))).toEqual([]);
    const plain = { ...round(0, full) };
    delete plain.meter;
    expect(hiveFacts(NEON_HIVE, plain)).toEqual([]);
  });
});
