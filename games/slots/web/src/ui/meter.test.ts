// 收集條的畫法（game-rules §12.7、驗收 H16）：亮幾格、還差幾格、存了多少，全照伺服器的狀態。
import { describe, expect, it } from 'vitest';
import type { MeterParams } from '../shared/domain';
import { NEON_HIVE } from '../shared/titles/neon-hive';
import { meterHelpHtml, meterHtml, meterRows } from './meter';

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
/** 收集條下面某一行（p 的 class）的字。 */
const line = (html: string, cls: string) =>
  text(new RegExp(`<p class="${cls}">(.*?)</p>`).exec(html)?.[1] ?? '');
const left = (html: string) => line(html, 'left');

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
    expect(left(h)).toBe('還差 12 格 · 存了 56');
  });

  it('從最下面一列往上填', () => {
    const c = cells(meterHtml(P, M(3, 24)));
    const bottom = Math.max(...c.map((x) => x.y));
    expect(c.filter((x) => x.on).every((x) => x.y === bottom)).toBe(true);
    expect(c.filter((x) => x.y === bottom)).toHaveLength(3);
  });

  it('存量是積分、加千分位', () => {
    expect(left(meterHtml(P, M(18, 1440)))).toBe('還差 1 格 · 存了 1,440');
  });

  it('空的蜂巢：全暗，還差 19 格', () => {
    const h = meterHtml(P, M(0, 0));
    expect(cells(h).some((c) => c.on)).toBe(false);
    expect(left(h)).toBe('還差 19 格 · 存了 0');
  });

  it('格數超過上限也只亮滿，不寫負的格數', () => {
    const h = meterHtml(P, M(21, 168));
    expect(cells(h).every((c) => c.on)).toBe(true);
    expect(left(h)).toBe('還差 0 格 · 存了 168');
  });

  it('還沒收到伺服器的狀態：全暗、不寫數字（不預先亮格）', () => {
    const h = meterHtml(P, null);
    expect(cells(h).some((c) => c.on)).toBe(false);
    expect(left(h)).toBe('');
  });

  it('主畫面寫滿了會怎樣（UX 審查：只寫還差幾格、存了多少，看不出滿了會發生什麼）：還沒收到狀態時也寫', () => {
    expect(line(meterHtml(P, M(7, 56)), 'rule')).toBe('滿了全部付給你');
    expect(line(meterHtml(P, null), 'rule')).toBe('滿了全部付給你');
  });

  it('讀屏念出格數與存量；圖本身不念', () => {
    const h = meterHtml(P, M(7, 56));
    expect(h).toContain('aria-valuenow="7"');
    expect(h).toContain('aria-valuemax="19"');
    expect(h).toContain('aria-valuetext="7／19 格，還差 12 格，存了 56 積分，滿了全部付給你"');
    expect(h).toMatch(/<svg[^>]* aria-hidden="true"/);
  });
});

describe('每一格的填入順序（花蜜飛進的那一格）', () => {
  it('data-i 是第幾個填的：亮的格就是前 n 個，最下面一列先', () => {
    const h = meterHtml(P, M(4, 32));
    const order = [
      ...h.matchAll(/<polygon class="(on|off)" data-cy="([\d.]+)" data-i="(\d+)"/g),
    ].map((m) => ({ on: m[1] === 'on', y: Number(m[2]), i: Number(m[3]) }));
    expect(order.map((c) => c.i).sort((a, b) => a - b)).toEqual(
      Array.from({ length: 19 }, (_, i) => i),
    );
    expect(
      order
        .filter((c) => c.on)
        .map((c) => c.i)
        .sort((a, b) => a - b),
    ).toEqual([0, 1, 2, 3]);
    const bottom = Math.max(...order.map((c) => c.y));
    expect(order.filter((c) => c.i < 3).every((c) => c.y === bottom)).toBe(true);
  });
});

describe('說明頁的蜂巢圖解（§12.7）', () => {
  const h = meterHelpHtml(NEON_HIVE, P, 2);
  const lit = [...h.matchAll(/<svg[^>]*>(.*?)<\/svg>/g)].map(
    (m) => (m[1]?.match(/class="on"/g) ?? []).length,
  );

  it('三張圖：存入一格、存到差一格、滿格', () => {
    expect(lit).toEqual([1, 18, 19]);
  });

  it('寫明每顆存幾倍線注（照目前線注換成積分）、滿幾格付出全部存量、溢出一起付出', () => {
    const s = text(h);
    expect(s).toContain('每一顆花蜜照這一局的線注存 8 倍、亮一格：線注 2 存 16 積分');
    expect(s).toContain('滿 19 格就把存下的積分全部付給你，蜂巢歸零');
    expect(s).toContain('多出來的花蜜，值一起付出，不留到下一輪');
  });

  it('寫明保留與歸零的條件（GLI-19 §6.9）', () => {
    const s = text(h);
    expect(s).toContain('換線注、換種子、遊戲改版都不會清空');
    expect(s).toContain('測試版更新、積分重設時，蜂巢跟著歸零');
  });

  it('圖解不是收集條本身：讀屏念成圖，不念成量表', () => {
    expect(h).not.toContain('role="meter"');
    expect(h.match(/role="img"/g)).toHaveLength(3);
  });

  it('不提示押高一點（§12.7 最後一點）', () => {
    expect(text(h)).not.toMatch(/押高|加大|提高線注/);
  });
});
