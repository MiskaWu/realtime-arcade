// 收集條（game-rules §12.7）：常駐在主畫面的蜂巢，亮的格數與存量全照伺服器的狀態（State.meter），不預先亮格。
// 已填的格是實心、空格只有框線，轉成灰階也分得出來；顏色由主題給（--meter-on、--meter-off、--meter-edge，styles 在 meter.css）。
import type { MeterParams, MeterState } from '../shared/domain';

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

/**
 * 收集條的內容：蜂巢圖與下面的「還差 n 格 · 存了 x」（積分）。從最下面一列往上、每列由左到右填。
 * state 是 null（還沒收到 Welcome）時全暗、不寫數字。
 */
export function meterHtml(p: MeterParams, state: MeterState | null): string {
  const rows = meterRows(p.cells);
  const widest = Math.max(...rows);
  const lit = state === null ? 0 : Math.min(Math.max(state.cells, 0), p.cells);
  const centers = rows.flatMap((n, row) =>
    Array.from({ length: n }, (_, i) => ({
      row,
      cx: PAD + ((widest - n) * W) / 2 + W / 2 + i * W,
      cy: PAD + R + row * 1.5 * R,
    })),
  );
  // 填的順序：最下面一列先，每列由左到右。
  const order = [...centers].sort((a, b) => b.row - a.row || a.cx - b.cx);
  const on = new Set(order.slice(0, lit));
  const polys = centers
    .map(
      (c) =>
        `<polygon class="${on.has(c) ? 'on' : 'off'}" data-cy="${r2(c.cy)}" points="${hexagon(c.cx, c.cy)}"/>`,
    )
    .join('');
  const width = 2 * PAD + widest * W;
  const height = 2 * PAD + 2 * R + (rows.length - 1) * 1.5 * R;
  const svg = `<svg viewBox="0 0 ${r2(width)} ${r2(height)}" aria-hidden="true" focusable="false">${polys}</svg>`;
  if (state === null) {
    return `<div class="hive" role="meter" aria-label="蜂巢" aria-valuemin="0" aria-valuemax="${String(p.cells)}" aria-valuenow="0" aria-valuetext="讀取中">${svg}<p class="left"></p></div>`;
  }
  const left = p.cells - lit;
  const banked = fmt(state.banked);
  const said = `${String(lit)}／${String(p.cells)} 格，還差 ${String(left)} 格，存了 ${banked} 積分`;
  return `<div class="hive" role="meter" aria-label="蜂巢" aria-valuemin="0" aria-valuemax="${String(p.cells)}" aria-valuenow="${String(lit)}" aria-valuetext="${said}">${svg}<p class="left"><span>還差 <b>${String(left)}</b> 格</span><span class="sep"> · </span><span>存了 <b>${banked}</b></span></p></div>`;
}
