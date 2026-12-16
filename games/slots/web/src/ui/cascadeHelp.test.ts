// 說明頁的連消圖解（game-rules §12.6）：數字全部從款式資料與線注算，和實際播放時面板上寫的一樣。
import { describe, expect, test } from 'vitest';
import { cascadeOf, hits } from '../shared/cascade';
import { NEON_GLACIER } from '../shared/titles/neon-glacier';
import { judge } from '../state/verify';
import { cascadeHelp, cascadeHelpHtml } from './cascadeHelp';

const t = NEON_GLACIER;
const f = cascadeOf(t);
if (f === null) throw new Error('第四款要有連消');

describe('連消的說明頁', () => {
  test('三個圖解依序是消除、掉落、結束；倍數照倍數軌', () => {
    const panels = cascadeHelp(t, f, 2);
    expect(panels.map((p) => [p.title, p.multiplier])).toEqual([
      ['消除', 1],
      ['掉落', 2],
      ['結束', 3],
    ]);
  });

  test('積分照賠付表乘線注：線注 2 時 J 3 連是 6；掉落後補入的 Q 湊成 Q 3 連 8，乘 ×2 是 16；合計 22', () => {
    const [cut, fall, end] = cascadeHelp(t, f, 2);
    expect(cut?.text).toContain('這裡是 J 3 連，6 積分');
    expect(fall?.text).toContain('補入的 Q 和往下掉的兩格湊成 Q 3 連，8 積分，乘 ×2 是 16 積分');
    expect(end?.text).toContain('這一局贏 22 積分');
  });

  // 圖要照規則接得起來，不只是照當初的畫法：中獎由驗算面板的判獎程式算，下一張是消除後同一輪往下掉、頂上補入（engine.md §5.7）。
  // 243 路不看列，所以掉落後的新中獎一定要用到補入或往下掉的格子；只用沒動過的格子，基本局就該中了。
  test('三張圖照連消的規則接得起來：每一張標出的中獎就是判獎的結果，下一張是消除後往下掉、頂上補入', () => {
    const panels = cascadeHelp(t, f, 1);
    const wild = new Set(t.symbols.filter((s) => s.kind === 'wild').map((s) => s.id));
    expect(panels.map((p) => judge(t, p.window).map((w) => [w.symbol, w.count]))).toEqual([
      [['JACK', 3]],
      [['QUEEN', 3]],
      [],
    ]);
    panels.forEach((p, k) => {
      expect(p.hit).toEqual(hits(t, wild, p.window, judge(t, p.window)));
      const next = panels[k + 1];
      if (next === undefined) return;
      for (let reel = 0; reel < t.reels; reel++) {
        const col = Array.from({ length: t.rows }, (_, row) => reel * t.rows + row);
        const kept = col.filter((i) => !p.hit.includes(i)).map((i) => p.window[i]);
        const g = t.rows - kept.length;
        expect(col.slice(g).map((i) => next.window[i])).toEqual(kept);
        expect(next.fresh.filter((i) => col.includes(i))).toEqual(col.slice(0, g));
      }
    });
    const fall = panels[1];
    expect(fall?.hit.some((i) => fall.fresh.includes(i))).toBe(true);
  });

  test('補入的格子畫會賠分的符號（不畫不賠的冰塊）：冰塊的圖是方框，套上虛線框會像空格，讀者看不出補了東西', () => {
    const paying = new Set(t.symbols.filter((s) => s.pays.some((p) => p > 0)).map((s) => s.id));
    for (const p of cascadeHelp(t, f, 1)) {
      expect(p.fresh.map((i) => paying.has(p.window[i] ?? ''))).toEqual(p.fresh.map(() => true));
    }
  });

  test('圖裡畫的是符號：盤面的每一格都有符號圖，中獎與補入的格子各有標記', () => {
    const html = cascadeHelpHtml(t, f, 1);
    const boards = html.match(/<div class="mb cb"[^>]*>.*?<\/div>/g) ?? [];
    expect(boards).toHaveLength(3);
    for (const b of boards) expect(b.match(/<img class="sym"/g)).toHaveLength(t.reels * t.rows);
    expect(boards[1]).toMatch(/<span class="hit new">[^<]*<img[^>]*data-s="QUEEN"/);
  });

  test('倍數軌一排照款式資料，最後一格寫「起」；寫出最多掉幾次', () => {
    const html = cascadeHelpHtml(t, f, 1);
    expect(html).toContain('<li>基本局<b>×1</b></li>');
    expect(html).toContain('<li>第 4 次起<b>×8</b></li>');
    expect(html).toContain(`最多掉 ${String(f.maxDrops)} 次`);
  });
});
