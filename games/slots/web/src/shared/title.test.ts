import { describe, expect, test } from 'vitest';
import { TITLES, pickTitle, stripIds, symbolName } from './title';

const files = import.meta.glob<string>('../../../titles/*/**/*.yaml', {
  query: '?raw',
  import: 'default',
  eager: true,
});

describe.each(TITLES)('$id', (t) => {
  const read = (f: string) => files[`../../../titles/${t.id}/${f}`] ?? '';

  test('呈現資料和款式資料相同', () => {
    const title = read('title.yaml');
    expect(title).toContain(`id: ${t.id}\n`);
    expect(title).toContain(`name: ${t.name}\n`);
    expect(title).toContain(`grid: {reels: ${t.reels}, rows: ${t.rows}}`);
    expect(title).toContain(`- id: ${t.evaluation.kind}\n`);

    const symbols = [
      ...title.matchAll(/\{code: "?(\w)"?, id: (\w+), name: ([^,]+), kind: (\w+)\}/g),
    ].map((m) => m.slice(1));
    expect(t.symbols.map((s) => [s.code, s.id, s.name, s.kind])).toEqual(symbols);

    const pays = [
      ...read('paytable.yaml').matchAll(/(\w+): \{3: (\d+), 4: (\d+), 5: (\d+)\}/g),
    ].map((m) => [m[1], ...m.slice(2).map(Number)]);
    expect(
      t.symbols.filter((s) => s.pays.some((p) => p > 0)).map((s) => [s.id, ...s.pays]),
    ).toEqual(pays);

    if (t.evaluation.kind === 'lines') {
      const lines = [...read('lines.yaml').matchAll(/- \[([\d, ]+)\]/g)].map((m) =>
        m[1]!.split(',').map(Number),
      );
      expect(t.evaluation.lines).toEqual(lines);
    }

    expect(t.strips).toEqual([...read('reels/rtp96.yaml').matchAll(/- "(.+)"/g)].map((m) => m[1]));

    const free =
      /- id: free-games\n\s+params:\n[^]*?awards: \{3: (\d+), 4: (\d+), 5: (\d+)\}\n\s+multiplier: (\d+)\n/.exec(
        title,
      );
    expect(t.freeGames).toEqual(
      free === null
        ? null
        : {
            awards: free.slice(1, 4).map(Number),
            multiplier: Number(free[4]),
            strips: [...read('free-reels.yaml').matchAll(/- "(.+)"/g)].map((m) => m[1]),
          },
    );
    expect(title.includes('- id: free-games')).toBe(t.freeGames !== null);
  });

  test('輪帶只用這一款的符號', () => {
    for (const reel of [...stripIds(t), ...stripIds(t, t.freeGames?.strips ?? [])]) {
      expect(reel).toHaveLength(reel.filter((id) => id !== '').length);
      expect(reel.length).toBeGreaterThanOrEqual(t.rows);
    }
  });
});

test('網址選款：沒有或不認得就是第一款', () => {
  expect(pickTitle('').id).toBe('neon-orchard');
  expect(pickTitle('?title=neon-orchard').id).toBe('neon-orchard');
  expect(pickTitle('?title=nope').id).toBe('neon-orchard');
  expect(symbolName(pickTitle(''), 'WILD')).toBe('百搭星');
  expect(symbolName(pickTitle(''), 'X')).toBe('X');
});
