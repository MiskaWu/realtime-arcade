// 收集條的畫法（game-rules §12.7、驗收 H16）：亮幾格、還差幾格、存了多少，全照伺服器的狀態。
import { describe, expect, it } from 'vitest';
import type { MeterParams } from '../shared/domain';
import { meterHtml, meterRows } from './meter';

const P: MeterParams = { kind: 'meter', symbol: 'NECTAR', cells: 19, value: 8 };
const M = (cells: number, banked: number) => ({ cells, banked, lastRoundId: '' });

/** 每一格的 [是否亮, 中心 y]，照畫的順序。 */
function cells(html: string): { on: boolean; y: number }[] {
  return [...html.matchAll(/<polygon class="(on|off)" data-cy="([\d.]+)"/g)].map((m) => ({
    on: m[1] === 'on',
    y: Number(m[2]),
  }));
}
const text = (html: string) =>
  html
    .replace(/<[^>]+>/g, '')
    .replace(/\s+/g, ' ')
    .trim();

describe('蜂巢的形狀', () => {
  it('19 格是 3、4、5、4、3 的六角形', () => {
    expect(meterRows(19)).toEqual([3, 4, 5, 4, 3]);
    expect(meterRows(7)).toEqual([2, 3, 2]);
  });

  it('不是六角形的格數，照 5 格一列排', () => {
    expect(meterRows(12)).toEqual([5, 5, 2]);
  });
});

describe('收集條', () => {
  it('亮的格數就是伺服器的格數，下面寫還差幾格、存了多少積分', () => {
    const h = meterHtml(P, M(7, 56));
    expect(cells(h)).toHaveLength(19);
    expect(cells(h).filter((c) => c.on)).toHaveLength(7);
    expect(text(h)).toBe('還差 12 格 · 存了 56');
  });

  it('從最下面一列往上填', () => {
    const c = cells(meterHtml(P, M(3, 24)));
    const bottom = Math.max(...c.map((x) => x.y));
    expect(c.filter((x) => x.on).every((x) => x.y === bottom)).toBe(true);
    expect(c.filter((x) => x.y === bottom)).toHaveLength(3);
  });

  it('存量是積分、加千分位', () => {
    expect(text(meterHtml(P, M(18, 1440)))).toBe('還差 1 格 · 存了 1,440');
  });

  it('空的蜂巢：全暗，還差 19 格', () => {
    const h = meterHtml(P, M(0, 0));
    expect(cells(h).some((c) => c.on)).toBe(false);
    expect(text(h)).toBe('還差 19 格 · 存了 0');
  });

  it('格數超過上限也只亮滿，不寫負的格數', () => {
    const h = meterHtml(P, M(21, 168));
    expect(cells(h).every((c) => c.on)).toBe(true);
    expect(text(h)).toBe('還差 0 格 · 存了 168');
  });

  it('還沒收到伺服器的狀態：全暗、不寫數字（不預先亮格）', () => {
    const h = meterHtml(P, null);
    expect(cells(h).some((c) => c.on)).toBe(false);
    expect(text(h)).toBe('');
  });

  it('讀屏念出格數與存量；圖本身不念', () => {
    const h = meterHtml(P, M(7, 56));
    expect(h).toContain('aria-valuenow="7"');
    expect(h).toContain('aria-valuemax="19"');
    expect(h).toContain('aria-valuetext="7／19 格，還差 12 格，存了 56 積分"');
    expect(h).toMatch(/<svg[^>]* aria-hidden="true"/);
  });
});
