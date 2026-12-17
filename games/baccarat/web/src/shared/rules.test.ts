// 牌面換算的期望值由 game-rules.md §2 的對映手算；規則常數逐項對照 Go 原始碼（規格的程式版），兩邊不一致就失敗。
import { describe, expect, it } from 'vitest';
import coreGo from '../../../internal/table/core.go?raw';
import rulesGo from '../../../internal/sim/rules/rules.go?raw';
import type { Area } from './rules';
import * as R from './rules';

describe('牌的編號 → 牌面（game-rules §2）', () => {
  const cases: [number, number, number, number][] = [
    // [編號, 花色, 牌面, 點數]
    [0, 0, 1, 1], // 黑桃 A
    [8, 0, 9, 9], // 黑桃 9
    [9, 0, 10, 0], // 黑桃 10
    [12, 0, 13, 0], // 黑桃 K
    [13, 1, 1, 1], // 紅心 A
    [26, 2, 1, 1], // 方塊 A
    [39, 3, 1, 1], // 梅花 A
    [51, 3, 13, 0], // 梅花 K
    [52, 0, 1, 1], // 第二副的黑桃 A
    [415, 3, 13, 0], // 第八副的梅花 K
  ];
  it.each(cases)('%d', (card, suit, rank, point) => {
    expect([R.suitOf(card), R.rankOf(card), R.pointOf(card)]).toEqual([suit, rank, point]);
  });
});

it('手牌點數是總和的個位數', () => {
  expect(R.handPoint([])).toBe(0);
  expect(R.handPoint([8, 7])).toBe(7); // 9 + 8 = 17
  expect(R.handPoint([4, 4 + 13, 12])).toBe(0); // 5 + 5 + K
});

// ── 讀 Go 原始碼：只認這兩個檔實際用到的寫法，讀不出來就丟錯（測試失敗），不會默默通過。

/** 常數的右邊：整數或整數相乘（可帶底線與型別），例如 `Unit = 20`、`StreamDeal byte = 1`。 */
function goConst(src: string, name: string): number {
  const m = new RegExp(`^\\s*(?:const\\s+)?${name}\\s+(?:[A-Za-z]+\\s+)?=\\s*([^\\n/]+)`, 'm').exec(
    src,
  );
  const expr = m?.[1]?.trim();
  if (expr === undefined) throw new Error(`Go 原始碼找不到常數 ${name}`);
  if (!/^[0-9_]+(\s*\*\s*[0-9_]+)*$/.test(expr))
    throw new Error(`${name} = ${expr}：不是整數或整數相乘`);
  return expr
    .split('*')
    .map((f) => Number(f.trim().replace(/_/g, '')))
    .reduce((a, b) => a * b, 1);
}

/** 時間長度常數換成毫秒，例如 `BetWindow = 12 * time.Second`。 */
function goDurationMs(src: string, name: string): number {
  const m = new RegExp(
    `^\\s*${name}\\s*=\\s*(?:([0-9_]+)\\s*\\*\\s*)?time\\.(Second|Millisecond)\\b`,
    'm',
  ).exec(src);
  if (m === null) throw new Error(`Go 原始碼找不到時間常數 ${name}`);
  const n = m[1] === undefined ? 1 : Number(m[1].replace(/_/g, ''));
  return n * (m[2] === 'Second' ? 1000 : 1);
}

/** 以區為鍵的陣列字面值，例如 `var limits = [NumAreas + 1]int64{AreaPlayer: 10_000, …}`。 */
function goKeyed(src: string, name: string): Record<string, string> {
  const m = new RegExp(
    `\\b${name}\\s*=\\s*(?:\\[[^\\]]*\\])+[A-Za-z0-9]*\\{([^\\n]*)\\}\\s*$`,
    'm',
  ).exec(src);
  if (m?.[1] === undefined) throw new Error(`Go 原始碼找不到單行的陣列 ${name}`);
  return Object.fromEntries(
    m[1].split(',').map((kv) => {
      const [k, v] = kv.split(':').map((s) => s.trim());
      if (k === undefined || v === undefined || k === '' || v === '')
        throw new Error(`${name} 讀不懂：${kv}`);
      return [k, v];
    }),
  );
}

const GO_AREA: Readonly<Record<string, Area>> = { AreaPlayer: 'P', AreaBanker: 'B', AreaTie: 'T' };
const GO_OUTCOME: Readonly<Record<string, Area>> = { PlayerWins: 'P', BankerWins: 'B', Tie: 'T' };

function areaOf(table: Readonly<Record<string, Area>>, goName: string): Area {
  const a = table[goName];
  if (a === undefined) throw new Error(`不認得 Go 的名字 ${goName}`);
  return a;
}

/** 派彩表：每一區一行 `AreaPlayer: {PlayerWins: {2, 1}, …},`。 */
function goPayouts(src: string): Record<Area, Record<Area, readonly [number, number]>> {
  const block = /\bpayouts\s*=\s*\[[^\]]*\]\[[^\]]*\]Payout\{\n([\s\S]*?)\n\}/.exec(src)?.[1];
  if (block === undefined) throw new Error('Go 原始碼找不到派彩表 payouts');
  const out: Partial<Record<Area, Record<Area, readonly [number, number]>>> = {};
  for (const line of block.split('\n')) {
    const row = /^\s*(\w+):\s*\{(.*)\},\s*$/.exec(line);
    if (row?.[1] === undefined || row[2] === undefined)
      throw new Error(`派彩表讀不懂這一行：${line}`);
    const cells: Partial<Record<Area, readonly [number, number]>> = {};
    for (const c of row[2].matchAll(/(\w+):\s*\{\s*([0-9]+),\s*([0-9]+)\s*\}/g)) {
      cells[areaOf(GO_OUTCOME, c[1] ?? '')] = [Number(c[2]), Number(c[3])];
    }
    out[areaOf(GO_AREA, row[1])] = cells as Record<Area, readonly [number, number]>;
  }
  return out as Record<Area, Record<Area, readonly [number, number]>>;
}

describe('前端規則常數 = Go 原始碼', () => {
  it.each([
    ['Unit', R.UNIT],
    ['CardsPerDeck', R.CARDS_PER_DECK],
    ['CardsPerSuit', R.CARDS_PER_SUIT],
    ['MaxPipRank', R.MAX_PIP_RANK],
    ['PointModulo', R.POINT_MODULO],
  ] as const)('rules.go 的 %s', (name, value) => {
    expect(value).toBe(goConst(rulesGo, name));
  });

  it('rules.go 的各區上限', () => {
    const limits = goKeyed(rulesGo, 'limits');
    const fromGo = Object.fromEntries(
      Object.entries(limits).map(([k, v]) => [areaOf(GO_AREA, k), Number(v.replace(/_/g, ''))]),
    );
    expect(R.LIMITS).toEqual(fromGo);
  });

  it('rules.go 的派彩表（三區 × 三種結果）', () => {
    expect(R.PAYOUTS).toEqual(goPayouts(rulesGo));
  });

  it('table/core.go 的協定版本與路單長度', () => {
    expect(R.PROTOCOL_VERSION).toBe(goConst(coreGo, 'ProtocolVersion'));
    expect(R.HISTORY_MAX).toBe(goConst(coreGo, 'historyLen'));
  });

  it('table/core.go 的下注時間', () => {
    expect(R.BET_WINDOW_MS).toBe(goDurationMs(coreGo, 'BetWindow'));
  });

  it('table/core.go 的前 4 張翻牌間隔（演出由第一張的翻牌時刻推回發牌開始）', () => {
    expect(R.DEAL_FIRST_FOUR_MS).toBe(goDurationMs(coreGo, 'DealFirstFour'));
  });
});

describe('賠率文字由派彩表算出', () => {
  it.each([
    ['P', '1 賠 1'],
    ['B', '1 賠 0.95'],
    ['T', '1 賠 8'],
  ] as const)('%s：%s', (area, text) => {
    expect(R.oddsText(area)).toBe(text);
  });
});

describe('畫面數值和規則相容（美術方向 §2、§5）', () => {
  it('每個籌碼都是一筆合法的注：押注單位的正整數倍、不超過最小的區上限', () => {
    const minLimit = Math.min(...Object.values(R.LIMITS));
    for (const chip of R.CHIPS) {
      expect(chip % R.UNIT, `籌碼 ${String(chip)}`).toBe(0);
      expect(chip, `籌碼 ${String(chip)}`).toBeGreaterThan(0);
      expect(chip, `籌碼 ${String(chip)}`).toBeLessThanOrEqual(minLimit);
    }
  });

  it('快截止的提示比下注時間短', () => {
    expect(R.LAST_CALL_MS).toBeGreaterThan(0);
    expect(R.LAST_CALL_MS).toBeLessThan(R.BET_WINDOW_MS);
  });
});
