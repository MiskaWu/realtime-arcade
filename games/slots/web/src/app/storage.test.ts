import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import type { SeedRecord } from '../shared/domain';
import { loadSeedRecord, saveSeedRecord } from './storage';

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
