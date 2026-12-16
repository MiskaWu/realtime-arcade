import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import type { SeedRecord } from '../shared/domain';
import { SENT_LIMIT } from '../state/game';
import type { Inflight } from '../state/game';
import {
  MISMATCHES,
  loadFlagged,
  loadInflight,
  loadMeter,
  loadPresented,
  loadSeedRecord,
  loadSent,
  saveFlagged,
  saveInflight,
  saveLogin,
  saveMeter,
  savePresented,
  saveSeedRecord,
  saveSent,
} from './storage';

/** 測試環境沒有 localStorage：換成一個看得到內容的替身，才分得出「真的移除」和「只是讀不到」。 */
class FakeStorage {
  readonly items = new Map<string, string>();
  getItem(k: string): string | null {
    return this.items.get(k) ?? null;
  }
  setItem(k: string, v: string): void {
    this.items.set(k, v);
  }
}

let store: FakeStorage;
beforeEach(() => {
  store = new FakeStorage();
  vi.stubGlobal('localStorage', store);
});
afterEach(() => {
  vi.unstubAllGlobals();
});

const REC: SeedRecord = {
  commit: 'p1',
  clientSeed: 'seed-1',
  version: 'v1',
  before: null,
  state: 'activated',
};

describe('換種子紀錄的儲存（game-rules §2.1）', () => {
  test.each(['sent', 'activated', 'diverted', 'closed'] as const)(
    '四種狀態都存得進、讀得回：%s',
    (state) => {
      saveSeedRecord('t', { ...REC, state });
      expect(loadSeedRecord('t')).toEqual({ ...REC, state });
    },
  );

  // D-2026-12-09-C-04：重設要真的把那一筆從 localStorage 拿掉，重新整理後才會照第一次進場啟用。
  test('存空值會把那一款的紀錄移除，其他款不動', () => {
    saveSeedRecord('t', REC);
    saveSeedRecord('other', { ...REC, commit: 'q1' });
    saveSeedRecord('t', null);
    const kept: unknown = JSON.parse(store.getItem('slots.seeds') ?? '{}');
    expect(kept).toEqual({ other: { ...REC, commit: 'q1' } });
    expect(loadSeedRecord('t')).toBeNull();
  });

  test('舊格式（只有「進行中或已結束」）與不認得的狀態當成沒有紀錄', () => {
    const old = { commit: 'p1', clientSeed: 'seed-1', version: 'v1', before: null, done: true };
    store.setItem('slots.seeds', JSON.stringify({ a: old, b: { ...REC, state: 'done' } }));
    expect(loadSeedRecord('a')).toBeNull();
    expect(loadSeedRecord('b')).toBeNull();
  });
});

describe('待決的局與最後一個已呈現的局號（game-rules §2.1 的 sessionStorage）', () => {
  let tab: FakeStorage;
  beforeEach(() => {
    tab = new FakeStorage();
    vi.stubGlobal('sessionStorage', tab);
  });

  const P: Inflight = {
    request: { type: 'spin', roundId: 'r1', lineBet: 5, commit: 'p1' },
    seed: { commit: 'p1', clientSeed: 'seed-1', version: 'v1', nextNonce: 3 },
    betUnits: 10,
  };

  test('存在 sessionStorage：重新整理讀得回，關分頁就沒有（localStorage 裡沒有）', () => {
    saveInflight('t', P);
    savePresented('t', 'r0');
    expect(loadInflight('t')).toEqual(P);
    expect(loadPresented('t')).toBe('r0');
    expect([...store.items.keys()]).toEqual([]);
  });

  test('存空值移除那一款，其他款不動', () => {
    saveInflight('t', P);
    saveInflight('other', { ...P, betUnits: 20 });
    saveInflight('t', null);
    expect(loadInflight('t')).toBeNull();
    expect(loadInflight('other')).toEqual({ ...P, betUnits: 20 });
  });

  test.each([
    ['不是旋轉請求', { ...P, request: { type: 'ack', roundId: 'r1' } }],
    ['序號不是數字', { ...P, seed: { ...P.seed, nextNonce: '3' } }],
    ['沒有總押注倍數', { request: P.request, seed: P.seed }],
    ['總押注倍數不是正整數', { ...P, betUnits: 0 }],
  ])('讀不懂的當成沒有：%s', (_, v) => {
    tab.setItem('slots.inflight', JSON.stringify({ t: v }));
    expect(loadInflight('t')).toBeNull();
  });

  test('換訪客：上一個訪客的待決局與已呈現局號一起清掉', () => {
    saveInflight('t', P);
    savePresented('t', 'r0');
    saveLogin({ token: 'x', expiresAt: 1 });
    expect(loadInflight('t')).toBeNull();
    expect(loadPresented('t')).toBe('');
  });
});

// 這個瀏覽器最後看到的收集條（game-rules §9.4）：Welcome 帶來的不同時只寫一句，所以讀不懂的當成沒看過。
describe('最後看到的收集條', () => {
  const M = { cells: 7, banked: 56, lastRoundId: 'r15' };

  test('存在 localStorage，每一款一份', () => {
    saveMeter('neon-hive', M);
    saveMeter('other', { ...M, cells: 1 });
    expect(loadMeter('neon-hive')).toEqual(M);
    expect(loadMeter('other')?.cells).toBe(1);
  });

  test.each([
    ['格數不是整數', { ...M, cells: 1.5 }],
    ['存量是負的', { ...M, banked: -1 }],
    ['局號不是字串', { ...M, lastRoundId: 3 }],
    ['不是物件', 'x'],
  ])('讀不懂的當成沒看過：%s', (_, v) => {
    store.setItem('slots.meter', JSON.stringify({ 'neon-hive': v }));
    expect(loadMeter('neon-hive')).toBeNull();
  });

  test('換訪客：上一個訪客看到的收集條不算數', () => {
    saveMeter('neon-hive', M);
    saveLogin({ token: 'x', expiresAt: 1 });
    expect(loadMeter('neon-hive')).toBeNull();
  });
});

// 暫停的局的原因是一張固定的表：狀態機多一種原因時，存回去讀得回來（漏了會在重新整理後默默丟掉提示）。
test('每一種不符的原因都存得回來', () => {
  for (const why of MISMATCHES) {
    const f = {
      reason: 'settled',
      roundId: 'r',
      why,
      sent: 1,
      got: 1,
      charged: 25,
      won: 0,
    } as const;
    saveFlagged('t', f);
    expect(loadFlagged('t'), why).toEqual(f);
  }
  expect(MISMATCHES).toContain('meterChain');
});

describe('送出過的玩家種子（game-rules §2.4「§2.3 第 1 點的強制範圍」）', () => {
  test('存在 localStorage，讀得回，順序不變', () => {
    saveSent(['a-1', 'b_2']);
    expect(loadSent()).toEqual(['a-1', 'b_2']);
    expect(store.items.has('slots.sent')).toBe(true);
  });

  test('不分款式、換訪客也不清：伺服器看過的值換一個訪客照樣看過', () => {
    saveSent(['a-1']);
    saveLogin({ token: 't', expiresAt: 1 });
    expect(loadSent()).toEqual(['a-1']);
  });

  test('讀到壞掉的值當成空的；格式不對的那一筆略過；超過上限只留最近的', () => {
    store.setItem('slots.sent', '{');
    expect(loadSent()).toEqual([]);
    store.setItem('slots.sent', '{"a":1}');
    expect(loadSent()).toEqual([]);
    store.setItem('slots.sent', JSON.stringify(['ok', 1, 'a b', '', 'x'.repeat(65), null, 'ok-2']));
    expect(loadSent()).toEqual(['ok', 'ok-2']);
    const many = Array.from({ length: SENT_LIMIT + 3 }, (_, i) => `s${String(i)}`);
    store.setItem('slots.sent', JSON.stringify(many));
    expect(loadSent()).toEqual(many.slice(3));
  });

  test('沒存過是空的', () => {
    expect(loadSent()).toEqual([]);
  });
});
