// 收集條（game-rules §12.7）：常駐在主畫面的蜂巢，亮的格數與存量全照伺服器的狀態（State.meter），不預先亮格。
// 已填的格是實心、空格只有框線，轉成灰階也分得出來；顏色由主題給（--meter-on、--meter-off、--meter-edge，styles 在 meter.css）。
import type { MeterParams, TitleView } from '../shared/domain';
import type { MeterFill } from '../shared/meter';
import { symbolName } from '../shared/title';

/** 六角形的外接圓半徑（viewBox 單位）；格與格之間留 GAP。 */
const R = 10;
const GAP = 1.2;
const W = Math.sqrt(3) * R;
const PAD = 2;

const fmt = (n: number): string => n.toLocaleString('en-US');
const r2 = (n: number): string => String(Math.round(n * 100) / 100);

/**
 * 每一列幾格，由上到下：格數是六角數（7、19、37…）時排成六角形，19 格就是 3、4、5、4、3；
 * 其他格數照 5 格一列排。
 */
export function meterRows(cells: number): number[] {
  for (let k = 1; 3 * k * (k + 1) + 1 <= cells; k++) {
    if (3 * k * (k + 1) + 1 === cells) {
      const top = Array.from({ length: k }, (_, i) => k + 1 + i);
      return [...top, 2 * k + 1, ...[...top].reverse()];
    }
  }
  const rows: number[] = [];
  for (let left = cells; left > 0; left -= 5) rows.push(Math.min(5, left));
  return rows;
}

/** 一格尖頂六角形的頂點。 */
function hexagon(cx: number, cy: number): string {
  const r = R - GAP / 2;
  return Array.from({ length: 6 }, (_, i) => {
    const a = (Math.PI / 3) * i - Math.PI / 2;
    return `${r2(cx + r * Math.cos(a))},${r2(cy + r * Math.sin(a))}`;
  }).join(' ');
}

/** 蜂巢圖：lit 是亮幾格（從最下面一列往上、每列由左到右）；每一格帶 data-i，是第幾個填的（花蜜飛進的那一格）。 */
function hiveSvg(p: MeterParams, lit: number): string {
  const rows = meterRows(p.cells);
  const widest = Math.max(...rows);
  const centers = rows.flatMap((n, row) =>
    Array.from({ length: n }, (_, i) => ({
      row,
      cx: PAD + ((widest - n) * W) / 2 + W / 2 + i * W,
      cy: PAD + R + row * 1.5 * R,
    })),
  );
  // 填的順序：最下面一列先，每列由左到右。
  const order = [...centers].sort((a, b) => b.row - a.row || a.cx - b.cx);
  const polys = centers
    .map((c) => {
      const i = order.indexOf(c);
      return `<polygon class="${i < lit ? 'on' : 'off'}" data-cy="${r2(c.cy)}" data-i="${String(i)}" points="${hexagon(c.cx, c.cy)}"/>`;
    })
    .join('');
  const width = 2 * PAD + widest * W;
  const height = 2 * PAD + 2 * R + (rows.length - 1) * 1.5 * R;
  return `<svg viewBox="0 0 ${r2(width)} ${r2(height)}" aria-hidden="true" focusable="false">${polys}</svg>`;
}

/** 收集條下面的規則一句：主畫面只寫還差幾格、存了多少，看不出滿了會發生什麼（UX 審查）；細節在說明頁。 */
const RULE = ['滿了', '全部付給你'];
/** 兩段各自不折，窄的時候只在兩段之間換行（不把「全部」拆開）。 */
const ruleHtml = `<p class="rule">${RULE.map((s) => `<span>${s}</span>`).join('')}</p>`;

/**
 * 收集條的內容：蜂巢圖、下面的「還差 n 格 · 存了 x」（積分）與規則一句。
 * state 是 null（還沒收到 Welcome）時全暗、不寫數字，規則照寫。
 */
export function meterHtml(p: MeterParams, state: MeterFill | null): string {
  const lit = state === null ? 0 : Math.min(Math.max(state.cells, 0), p.cells);
  const svg = hiveSvg(p, lit);
  if (state === null) {
    return `<div class="hive" role="meter" aria-label="蜂巢" aria-valuemin="0" aria-valuemax="${String(p.cells)}" aria-valuenow="0" aria-valuetext="讀取中">${svg}<p class="left"></p>${ruleHtml}</div>`;
  }
  const left = p.cells - lit;
  const banked = fmt(state.banked);
  const said = `${String(lit)}／${String(p.cells)} 格，還差 ${String(left)} 格，存了 ${banked} 積分，${RULE.join('')}`;
  return `<div class="hive" role="meter" aria-label="蜂巢" aria-valuemin="0" aria-valuemax="${String(p.cells)}" aria-valuenow="${String(lit)}" aria-valuetext="${said}">${svg}<p class="left"><span>還差 <b>${String(left)}</b> 格</span><span class="sep"> · </span><span>存了 <b>${banked}</b></span></p>${ruleHtml}</div>`;
}

/**
 * 說明頁的蜂巢圖解（game-rules §12.7；GLI-19 v4.0 §6.9 要揭露保留與歸零的條件）：存入一格、存到差一格、滿格，
 * 積分照目前的線注算。不寫「押高一點」之類的話：每一格的值照存入那一局的線注，押多押少都不影響之後的格子。
 */
export function meterHelpHtml(t: TitleView, p: MeterParams, lineBet: number): string {
  const name = symbolName(t, p.symbol);
  const one = p.value * lineBet;
  const panels = [
    {
      lit: 1,
      title: '存入',
      text: `盤面上每一顆${name}照這一局的線注存 ${String(p.value)} 倍、亮一格：線注 ${fmt(lineBet)} 存 ${fmt(one)} 積分。`,
    },
    {
      lit: p.cells - 1,
      title: '保留',
      text: `每一格的值在存入時就定了。換線注、換種子、遊戲改版都不會清空，也不改變已經存下的值。`,
    },
    {
      lit: p.cells,
      title: '滿格',
      text: `滿 ${String(p.cells)} 格就把存下的積分全部付給你，蜂巢歸零；那一局多出來的${name}，值一起付出，不留到下一輪。`,
    },
  ];
  const items = panels
    .map(
      (x) =>
        `<li><div class="mh-hive" role="img" aria-label="${x.title}：亮 ${String(x.lit)}／${String(p.cells)} 格">${hiveSvg(p, x.lit)}</div><p class="hn"><b>${x.title}</b><span>${String(x.lit)}／${String(p.cells)} 格</span></p><p>${x.text}</p></li>`,
    )
    .join('');
  return `<section class="hh mh" aria-label="蜂巢"><h3>蜂巢（線注 ${fmt(lineBet)}）</h3><ol>${items}</ol><p>測試版更新、積分重設時，蜂巢跟著歸零。</p></section>`;
}
