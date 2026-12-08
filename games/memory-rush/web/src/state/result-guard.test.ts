import { describe, expect, test } from 'vitest';
import { HeldInputs, RESULT_GUARD_MS, RESULT_QUIET_MS, resultReady } from './result-guard';

/** 面板在 0 毫秒出現，照時間表按放；回傳每 10 毫秒問一次時，第一次可以按的時間。 */
function readyAt(script: readonly [at: number, act: 'press' | 'release', id: string][]): number {
  const held = new HeldInputs();
  const todo = [...script];
  for (let now = -2000; now <= 10_000; now += 10) {
    for (let next = todo[0]; next !== undefined && next[0] <= now; next = todo[0]) {
      todo.shift();
      held[next[1]](next[2], next[0]);
    }
    if (now >= 0 && resultReady(0, now, held)) return now;
  }
  return Infinity;
}

describe('結算防誤觸', () => {
  test('沒有人在按：時間到就開放', () => {
    expect(readyAt([])).toBe(RESULT_GUARD_MS);
  });

  test.each(['滑鼠', '空白鍵'])('%s 在開放前按下、過了時間才放開：放開那一下不算', (id) => {
    const up = RESULT_GUARD_MS + 470;
    expect(
      readyAt([
        [260, 'press', id],
        [up, 'release', id],
      ]),
    ).toBe(up + RESULT_QUIET_MS);
  });

  test('面板出現之前就按著、一直不放：不開放', () => {
    expect(readyAt([[-500, 'press', '空白鍵']])).toBe(Infinity);
  });

  test('兩個都按著，放開其中一個還不算停手', () => {
    expect(
      readyAt([
        [-100, 'press', '滑鼠'],
        [-100, 'press', '空白鍵'],
        [1200, 'release', '空白鍵'],
        [3000, 'release', '滑鼠'],
      ]),
    ).toBe(3000 + RESULT_QUIET_MS);
  });

  test('每 150 毫秒連點三秒：停手之後才開放', () => {
    const script: [number, 'press' | 'release', string][] = [];
    for (let t = -300; t <= 3000; t += 150) {
      script.push([t, 'press', '空白鍵'], [t + 50, 'release', '空白鍵']);
    }
    expect(readyAt(script)).toBe(3050 + RESULT_QUIET_MS);
  });

  test('失焦時按著的不算按著', () => {
    const held = new HeldInputs();
    held.press('空白鍵', 0);
    held.releaseAll();
    expect(resultReady(0, RESULT_GUARD_MS, held)).toBe(true);
  });
});
