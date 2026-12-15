// 說明頁的鎖定重轉圖解（game-rules §12.5 最後一點；GLI-19 v4.0 §6.4.1 要說明頁講清楚追加流程）。
// 四個小盤面依序講：幾顆觸發、出新的補回次數、次數用完收下全部、全滿的滿盤獎。數字全部從款式資料與目前線注算，
// 面額只用款式資料裡有的值，單位是總押注（規格 neon-geode.md §4 第 2 步）：玩家在說明頁看到的積分和實際播放時格子上寫的一樣。
import type { HoldRespin, TitleView } from '../shared/domain';
import { symbolName } from '../shared/title';

export interface HoldPanel {
  readonly title: string;
  readonly text: string;
  /** 每格的積分，與盤面對齊（輪 × 列數 + 列）、空格 0。 */
  readonly credits: readonly number[];
  /** 標成這一轉新鎖住的格子。 */
  readonly fresh: readonly number[];
  readonly left: number;
}

const fmt = (n: number): string => n.toLocaleString('en-US');

/** 觸發時晶簇的位置，散在每一輪，看得出不必連在一起。 */
const START = [1, 3, 5, 8, 10, 12] as const;
/** 出新的那一格。 */
const FRESH = 6;

export function holdHelp(
  t: TitleView,
  f: HoldRespin,
  lineBet: number,
  units: number,
): readonly HoldPanel[] {
  const cells = t.reels * t.rows;
  const kinds = [...new Set(f.values)].sort((a, b) => a - b);
  const face = (k: number): number => (kinds[k % kinds.length] ?? 0) * units * lineBet;
  const name = symbolName(t, f.symbol);
  // 觸發的顆數比示意位置多時（之後的款式），多的接著往後放
  const at = [...START, ...Array.from({ length: cells }, (_, i) => i)]
    .filter((i, n, all) => all.indexOf(i) === n && i !== FRESH)
    .slice(0, f.trigger);
  const start = Array<number>(cells).fill(0);
  at.forEach((i, n) => {
    start[i] = face(n);
  });
  const more = start.slice();
  more[FRESH] = face(1);
  const full = more.map((c) => (c > 0 ? c : face(0)));
  const sum = more.reduce((a, b) => a + b, 0);
  return [
    {
      title: '觸發',
      text: `盤面上 ${String(f.trigger)} 顆以上${name}就觸發：${name}鎖住並寫上積分，其他格重轉 ${String(f.respins)} 次，不用再按，也不另外扣分。`,
      credits: start,
      fresh: at,
      left: f.respins,
    },
    {
      title: '出新的',
      text: `每一轉，每個空格有 ${f.odds} 的機會出新的${name}；出了新的，次數補回 ${String(f.respins)} 次。`,
      credits: more,
      fresh: [FRESH],
      left: f.respins,
    },
    {
      title: '收下',
      text: `次數用完就結束，收下所有${name}的積分：這裡是 ${fmt(sum)} 積分。`,
      credits: more,
      fresh: [],
      left: 0,
    },
    {
      title: '滿盤獎',
      text: `${String(cells)} 格全滿就結束，除了收下積分，再加滿盤獎 ${fmt(f.full * units * lineBet)} 積分（${String(f.full)} 倍總押注）。`,
      credits: full,
      fresh: [],
      left: 0,
    },
  ];
}

/**
 * 一個面額盤面（說明頁的圖解、紀錄頁的每一轉共用）：鎖住的格子寫積分，新鎖住的加粗框。
 * 外層要設 --rows（列數）。label 是整個盤面的文字替代。
 */
export function creditBoard(
  credits: readonly number[],
  fresh: readonly number[],
  label: string,
): string {
  const cells = credits
    .map((c, i) => {
      const cls = [c > 0 ? 'on' : '', fresh.includes(i) ? 'new' : ''].filter((x) => x !== '');
      return `<span${cls.length === 0 ? '' : ` class="${cls.join(' ')}"`}>${c > 0 ? fmt(c) : ''}</span>`;
    })
    .join('');
  return `<div class="mb" role="img" aria-label="${label}">${cells}</div>`;
}

export function holdHelpHtml(t: TitleView, f: HoldRespin, lineBet: number, units: number): string {
  const cells = t.reels * t.rows;
  const items = holdHelp(t, f, lineBet, units)
    .map((p) => {
      const locked = p.credits.filter((c) => c > 0).length;
      const label = `${p.title}：鎖住 ${String(locked)}／${String(cells)} 格，剩 ${String(p.left)} 次`;
      return `<li>${creditBoard(p.credits, p.fresh, label)}<p class="hn"><b>${p.title}</b><span>剩 ${String(p.left)} 次</span></p><p>${p.text}</p></li>`;
    })
    .join('');
  return `<section class="hh" aria-label="鎖定重轉"><h3>鎖定重轉（線注 ${fmt(lineBet)}）</h3><ol style="--rows:${String(t.rows)}">${items}</ol></section>`;
}
