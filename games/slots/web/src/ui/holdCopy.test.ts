// 鎖定重轉播放時贏分面板的文字（game-rules §12.5）。介面審查擋下的兩件在這裡釘住：
// 基本局有路數贏分時，格子的加總不等於贏分，面板要把路數那一筆分開寫；「這一轉新鎖了哪些」要有一行字留到下一轉，不只靠 0.6 秒的框。
import { describe, expect, test } from 'vitest';
import type { Round } from '../shared/domain';
import { holdOf, holdPlan } from '../shared/respin';
import type { HoldPlan } from '../shared/respin';
import { NEON_GEODE } from '../shared/titles/neon-geode';
import { holdCounterText, holdEndText, holdLabel, holdTriggerText } from './holdCopy';

const f = holdOf(NEON_GEODE) ?? undefined;
if (f === undefined) throw new Error('第三款要有鎖定重轉');

// 線注 1：面額是線注倍數（25 = 1 倍總押注）。觸發 6 顆，第 1 轉出 1 顆新的，第 2、3、4 轉沒有新的。
const start = [25, 0, 50, 0, 75, 0, 25, 0, 0, 0, 0, 125, 0, 200, 0];
const more = start.map((v, i) => (i === 1 ? 50 : v));
const sub = (values: number[], index: number) => ({
  index,
  stops: [0, 0, 0, 0, 0],
  window: [],
  wins: [],
  values,
});
const round = (over: Partial<Round>): Round => ({
  roundId: 'r',
  titleId: 'neon-geode',
  versionId: 'rtp96',
  versionHash: 'h',
  rulesVersion: 1,
  lineBet: 1,
  totalBet: 25,
  commit: 'c',
  clientSeed: 's',
  nonce: 0,
  stops: [0, 0, 0, 0, 0],
  window: [],
  wins: [],
  totalWin: 0,
  balanceBefore: 5000,
  balanceAfter: 5000,
  timeMs: 0,
  values: start,
  subs: [sub(more, 1), sub(more, 2), sub(more, 3), sub(more, 4)],
  ...over,
});
const collect = { line: 0, symbol: 'CLUSTER', count: 7, multiplier: 550, amount: 550 };
const ways = { line: 0, symbol: 'JACK', count: 3, multiplier: 30, amount: 30 };

function plan(r: Round): HoldPlan {
  const p = f === undefined ? null : holdPlan(r, f);
  if (p === null) throw new Error('要觸發');
  return p;
}

describe('鎖定重轉播放時的贏分面板', () => {
  const withWays = plan(round({ wins: [ways, collect], totalWin: 580 }));
  const noWays = plan(round({ wins: [collect], totalWin: 550 }));

  test('觸發那一刻：幾顆、重轉幾次', () => {
    expect(holdTriggerText(NEON_GEODE, withWays.start)).toBe('6 顆晶簇，鎖定重轉 3 次');
  });

  test('基本局有路數贏分：標籤寫出路數那一筆，大字 = 路數 + 格子加總', () => {
    expect(holdLabel(withWays)).toBe('贏分（含路數 30）');
    expect(holdLabel(noWays)).toBe('贏分');
  });

  test('每一轉兩行：剩幾次與鎖住幾格，再一行這一轉的結果，留到下一轉', () => {
    const [first, second] = withWays.spins;
    if (first === undefined || second === undefined) throw new Error('要有兩轉');
    expect(holdCounterText(NEON_GEODE, first, withWays)).toBe(
      '●●● 剩 3 次 · 鎖住 7／15\n這一轉新鎖 1 格，次數補回 3',
    );
    expect(holdCounterText(NEON_GEODE, second, withWays)).toBe(
      '●●○ 剩 2 次 · 鎖住 7／15\n這一轉沒有新的',
    );
  });

  test('結束：有路數贏分時分開寫，兩筆相加等於贏分；沒有就只寫收下', () => {
    expect(holdEndText(withWays)).toBe('路數 30＋收下 7 顆 550');
    expect(holdEndText(noWays)).toBe('收下 7 顆 · 550');
  });

  test('全滿：滿盤獎另起一行', () => {
    const full = Array<number>(15).fill(25);
    const bonus = { ...collect, count: 15, multiplier: 3000, amount: 3000 };
    const p = plan(
      round({
        subs: [sub(full, 1)],
        wins: [ways, { ...collect, count: 15, amount: 375 }, bonus],
        totalWin: 3405,
      }),
    );
    expect(holdEndText(p)).toBe('路數 30＋收下 15 顆 375\n滿盤獎 3,000');
  });
});
