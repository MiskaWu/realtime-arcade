// 說明頁的鎖定重轉圖解（game-rules §12.5 最後一點）：幾顆觸發、鎖住帶積分、出新的補回次數、收下全部、全滿的滿盤獎與它的積分。
import { describe, expect, test } from 'vitest';
import { NEON_GEODE } from '../shared/titles/neon-geode';
import { holdOf } from '../shared/respin';
import { holdHelp, holdHelpHtml } from './holdHelp';

const f = holdOf(NEON_GEODE);
if (f === null) throw new Error('第三款要有鎖定重轉');
const cells = NEON_GEODE.reels * NEON_GEODE.rows;
const UNITS = 25;

describe('鎖定重轉的圖解', () => {
  test('四格依序是觸發、出新的、收下、滿盤獎', () => {
    expect(holdHelp(NEON_GEODE, f, 1, UNITS).map((p) => p.title)).toEqual([
      '觸發',
      '出新的',
      '收下',
      '滿盤獎',
    ]);
  });

  test('觸發那一格剛好是觸發的顆數，次數是重轉次數，說明寫出顆數與次數', () => {
    const [start] = holdHelp(NEON_GEODE, f, 1, UNITS);
    expect(start?.credits.filter((c) => c > 0)).toHaveLength(f.trigger);
    expect(start?.left).toBe(f.respins);
    expect(start?.text).toContain(`${String(f.trigger)} 顆以上晶簇`);
    expect(start?.text).toContain(`重轉 ${String(f.respins)} 次`);
  });

  test('出新的那一格只多一顆、標成新鎖住，次數補回', () => {
    const [start, fresh] = holdHelp(NEON_GEODE, f, 1, UNITS);
    expect(fresh?.fresh).toHaveLength(1);
    const i = fresh?.fresh[0] ?? -1;
    expect(start?.credits[i]).toBe(0);
    expect(fresh?.credits[i]).toBeGreaterThan(0);
    expect(fresh?.left).toBe(f.respins);
    expect(fresh?.text).toContain(f.odds);
  });

  // 面額的單位是總押注（規格 neon-geode.md §4 第 2 步）：線注 1 時一顆最少 25 積分，和實際播放時格子上寫的一樣。
  test('面額只用款式資料裡有的值，積分是面額乘總押注', () => {
    for (const lineBet of [1, 2, 10]) {
      for (const p of holdHelp(NEON_GEODE, f, lineBet, UNITS)) {
        for (const c of p.credits.filter((x) => x > 0)) {
          expect(f.values).toContain(c / (lineBet * UNITS));
        }
      }
    }
  });

  test('收下那一格次數用完，說明寫的積分等於格子上的加總', () => {
    const [, , end] = holdHelp(NEON_GEODE, f, 2, UNITS);
    expect(end?.left).toBe(0);
    const sum = (end?.credits ?? []).reduce((a, b) => a + b, 0);
    expect(end?.text).toContain(`這裡是 ${sum.toLocaleString('en-US')} 積分`);
  });

  test('滿盤獎那一格全滿，說明寫出照目前線注算的滿盤獎積分與倍數', () => {
    const [, , , full] = holdHelp(NEON_GEODE, f, 2, UNITS);
    expect(full?.credits.filter((c) => c > 0)).toHaveLength(cells);
    expect(full?.text).toContain(`${(f.full * UNITS * 2).toLocaleString('en-US')} 積分`);
    expect(full?.text).toContain(`${String(f.full)} 倍總押注`);
  });

  test('畫成 HTML：每格一個盤面、標出剩幾次，盤面有文字替代', () => {
    const html = holdHelpHtml(NEON_GEODE, f, 1, UNITS);
    expect(html.match(/class="mb"/g)).toHaveLength(4);
    expect(html).toContain(`剩 ${String(f.respins)} 次`);
    expect(html).toContain('剩 0 次');
    expect(html.match(/role="img"/g)).toHaveLength(4);
  });
});
