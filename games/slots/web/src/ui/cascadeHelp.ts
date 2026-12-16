// 說明頁的連消圖解（game-rules §12.6 說明頁那一點；GLI-19 v4.0 §6.4.1 要說明頁講清楚追加流程與倍數的單位）。
// 三個小盤面依序講：中獎的格子消除、上方往下掉並補入新的再判一次、不再中獎就結束；下面一排是倍數軌。
// 盤面是示意（不是哪一組停點），但中獎由驗算面板的判獎程式算、掉落照 engine.md §5.7：最便宜的符號在前 3 輪的中間列 3 連；
// 消除後第 2 輪頂上補入第二便宜的符號，和往下掉的兩格湊成 3 連（243 路不看列，新的中獎一定要用到動過的格子）。
// 補入的格子都畫會賠分、但連不成線的符號：不賠的冰塊是方框，套上虛線框會像空格。
import type { Cascade, TitleView } from '../shared/domain';
import { hits } from '../shared/cascade';
import { symbolName } from '../shared/title';
import { judge } from '../state/verify';
import { symbolImg } from './symbols';

const fmt = (n: number): string => n.toLocaleString('en-US');

export interface CascadePanel {
  readonly title: string;
  readonly text: string;
  /** 這一張的盤面（符號 id；盤面索引：輪 × 列數 + 列）。 */
  readonly window: readonly string[];
  /** 這一張中獎、會消除的格子。 */
  readonly hit: readonly number[];
  /** 新補入的格子。 */
  readonly fresh: readonly number[];
  /** 這一張的倍數。 */
  readonly multiplier: number;
}

/** 消除 hit 之後同一輪往下掉，每一輪頂上補入 fill 給的符號（engine.md §5.7）；回傳新盤面與補入的格子。 */
function drop(
  t: TitleView,
  window: readonly string[],
  hit: readonly number[],
  fill: (reel: number) => string,
): [string[], number[]] {
  const out = [...window];
  const fresh: number[] = [];
  for (let reel = 0; reel < t.reels; reel++) {
    const col = Array.from({ length: t.rows }, (_, row) => reel * t.rows + row);
    const kept = col.filter((i) => !hit.includes(i)).map((i) => window[i] ?? '');
    const g = t.rows - kept.length;
    out.splice(reel * t.rows, t.rows, ...Array.from({ length: g }, () => fill(reel)), ...kept);
    fresh.push(...col.slice(0, g));
  }
  return [out, fresh];
}

export function cascadeHelp(t: TitleView, f: Cascade, lineBet: number): readonly CascadePanel[] {
  const normal = t.symbols.filter((s) => s.kind === 'normal');
  const paying = normal.filter((s) => s.pays.some((p) => p > 0)).map((s) => s.id);
  const a = paying.at(-1) ?? '';
  const b = paying.at(-2) ?? '';
  // 不會中獎的格子：前 3 輪用不賠的符號；第 4 輪起放其他符號，前 3 輪沒有它們，不會連成線
  const blank = normal.find((s) => s.pays.every((p) => p === 0))?.id ?? a;
  const others = paying.slice(0, -2);
  const wild = new Set(t.symbols.filter((s) => s.kind === 'wild').map((s) => s.id));
  const at = (reel: number, row: number): number => reel * t.rows + row;
  const base = Array.from({ length: t.reels * t.rows }, (_, i) =>
    i < 3 * t.rows ? blank : (others[(i - 3 * t.rows) % Math.max(others.length, 1)] ?? blank),
  );
  for (const reel of [0, 1, 2]) base[at(reel, 1)] = a;
  base[at(0, 0)] = b;
  base[at(2, 0)] = b;
  const judged = (window: readonly string[]): { hit: number[]; pay: number } => {
    const wins = judge(t, window);
    return {
      hit: hits(t, wild, window, wins),
      pay: wins.reduce((s, w) => s + w.multiplier, 0) * lineBet,
    };
  };
  const one = judged(base);
  // 前 3 輪補入的符號各不相同，也不和同盤前 3 輪的其他符號相同，所以只有第 2 輪補入的 b 連得成線
  const fill = (i: number): string => others[i] ?? blank;
  const [second, fresh2] = drop(t, base, one.hit, (reel) =>
    reel === 1 ? b : fill(reel === 0 ? 0 : 1),
  );
  const two = judged(second);
  const [third, fresh3] = drop(t, second, two.hit, (reel) => fill(2 + reel));
  const m2 = f.ladder[Math.min(1, f.ladder.length - 1)] ?? 1;
  const nameA = symbolName(t, a);
  const nameB = symbolName(t, b);
  // 中文與英數之間留一格空白：「這裡是 J 3 連」「補入的 Q 和」；中文名不加（「這裡是冰斧 3 連」）
  const latin = (s: string): boolean => /^[A-Za-z0-9]/.test(s);
  const lead = (s: string): string => (latin(s) ? ` ${s}` : s);
  const mid = (s: string): string => (latin(s) ? ` ${s} ` : s);
  return [
    {
      title: '消除',
      text: `中獎的格子（金框）消失。這裡是${lead(nameA)} 3 連，${fmt(one.pay)} 積分。`,
      window: base,
      hit: one.hit,
      fresh: [],
      multiplier: f.ladder[0] ?? 1,
    },
    {
      title: '掉落',
      text: `同一輪上面的往下掉，空位由上方補入新的符號（虛線框），再判一次。第 2 輪頂上補入的${mid(nameB)}和往下掉的兩格湊成${lead(nameB)} 3 連，${fmt(two.pay)} 積分，乘 ×${String(m2)} 是 ${fmt(two.pay * m2)} 積分。`,
      window: second,
      hit: two.hit,
      fresh: fresh2,
      multiplier: m2,
    },
    {
      title: '結束',
      text: `沒有再中獎就結束，這一局贏 ${fmt(one.pay + two.pay * m2)} 積分。連消不用再按，也不另外扣分。`,
      window: third,
      hit: judged(third).hit,
      fresh: fresh3,
      multiplier: f.ladder[Math.min(2, f.ladder.length - 1)] ?? 1,
    },
  ];
}

/** 一個示意盤面：每一格畫符號，中獎的格子金框、新補入的虛線框。外層要設 --rows（列數）。 */
function board(t: TitleView, p: CascadePanel, label: string): string {
  const spans = p.window
    .map((id, i) => {
      const cls = [p.hit.includes(i) ? 'hit' : '', p.fresh.includes(i) ? 'new' : ''].filter(
        (x) => x !== '',
      );
      return `<span${cls.length === 0 ? '' : ` class="${cls.join(' ')}"`}>${symbolImg(t.id, id)}</span>`;
    })
    .join('');
  return `<div class="mb cb" role="img" aria-label="${label}">${spans}</div>`;
}

export function cascadeHelpHtml(t: TitleView, f: Cascade, lineBet: number): string {
  const items = cascadeHelp(t, f, lineBet)
    .map((p) => {
      const label = `${p.title}：中獎 ${String(p.hit.length)} 格，新補入 ${String(p.fresh.length)} 格，倍數 ×${String(p.multiplier)}`;
      return `<li>${board(t, p, label)}<p class="hn"><b>${p.title}</b><span>×${String(p.multiplier)}</span></p><p>${p.text}</p></li>`;
    })
    .join('');
  const rungs = f.ladder
    .map(
      (m, i) =>
        `<li>${i === 0 ? '基本局' : i === f.ladder.length - 1 ? `第 ${String(i)} 次起` : `第 ${String(i)} 次`}<b>×${String(m)}</b></li>`,
    )
    .join('');
  const rule =
    `每掉一次，倍數軌往右一格，到最後一格就停在那裡；乘的是那一次掉落的贏分（賠付表的積分 × 路數 × 倍數）。` +
    `最多掉 ${String(f.maxDrops)} 次，第 ${String(f.maxDrops)} 次照樣付錢、不再消除。`;
  return `<section class="hh" aria-label="連消"><h3>連消（線注 ${fmt(lineBet)}）</h3><ol class="cs" style="--rows:${String(t.rows)}">${items}</ol><ol class="lh" aria-label="倍數軌">${rungs}</ol><p>${rule}</p></section>`;
}
