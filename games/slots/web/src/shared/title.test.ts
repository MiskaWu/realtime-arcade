import { expect, test } from 'vitest';
import { LINES, STRIPS, SYMBOLS } from './title';

const DIR = '../../../titles/neon-orchard/';
const files = import.meta.glob<string>('../../../titles/neon-orchard/**/*.yaml', {
  query: '?raw',
  import: 'default',
  eager: true,
});
const read = (f: string) => files[DIR + f] ?? '';

test('呈現資料和款式資料相同', () => {
  const symbols = [
    ...read('title.yaml').matchAll(/\{code: "?(\w)"?, id: (\w+), name: ([^,]+), kind/g),
  ].map((m) => m.slice(1));
  expect(SYMBOLS.map((s) => [s.code, s.id, s.name])).toEqual(symbols);

  const pays = [...read('paytable.yaml').matchAll(/(\w+): \{3: (\d+), 4: (\d+), 5: (\d+)\}/g)].map(
    (m) => [m[1], ...m.slice(2).map(Number)],
  );
  expect(SYMBOLS.map((s) => [s.id, ...s.pays])).toEqual(pays);

  const lines = [...read('lines.yaml').matchAll(/- \[([\d, ]+)\]/g)].map((m) =>
    m[1]!.split(',').map(Number),
  );
  expect(LINES).toEqual(lines);

  expect(STRIPS).toEqual([...read('reels/rtp96.yaml').matchAll(/- "(.+)"/g)].map((m) => m[1]));
});
