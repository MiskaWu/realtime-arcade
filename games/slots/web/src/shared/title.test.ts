import { describe, expect, test } from 'vitest';
import { cascadeOf } from './cascade';
import { meterOf } from './meter';
import { holdOf } from './respin';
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

    const strips = (v: string) =>
      [...read(`reels/${v}.yaml`).matchAll(/- "(.+)"/g)].map((m) => m[1]);
    expect(t.strips).toEqual(strips('rtp96'));

    // 驗算依版本雜湊找回當時的資料（game-rules §9 第 3 步）：每個版本的 id、RTP 與輪帶都要和資料檔相同，順序照 title.yaml。
    const versions = [
      ...title.matchAll(/- \{id: (\w+), reels: reels\/(\w+)\.yaml, rtp: "(\d+\/\d+)"\}/g),
    ].map((m) => ({ id: m[1], rtp: m[3], strips: strips(m[2] ?? '') }));
    expect(versions.length).toBeGreaterThan(0);
    expect(t.versions).toEqual(versions);

    const params = /params: \{min_count: (\d+)(?:, units: (\d+))?/.exec(title);
    expect(t.evaluation.minCount).toBe(Number(params?.[1]));
    if (t.evaluation.kind === 'ways') expect(t.evaluation.units).toBe(Number(params?.[2]));

    // 追加流程：資料檔有哪一個機制，呈現資料就是哪一種，參數逐字相同
    const f = holdOf(t);
    expect(title.includes('- id: hold-respin\n')).toBe(f !== null);
    if (f !== null) {
      expect(title).toContain(
        `params: {symbol: ${f.symbol}, trigger: ${f.trigger}, respins: ${f.respins}, odds: "${f.odds}", values: [${f.values.join(', ')}], full: ${f.full}}`,
      );
    }

    const c = cascadeOf(t);
    expect(title.includes('- id: cascade\n')).toBe(c !== null);
    if (c !== null) {
      expect(title).toContain(
        `params: {ladder: [${c.ladder.join(', ')}], max_drops: ${c.maxDrops}}`,
      );
    }

    // 收集條的參數和 title.yaml 相同；沒有 meter 的款式查不到參數（game-rules §9.4）。
    const m = meterOf(t);
    expect(title.includes('- id: meter\n')).toBe(m !== null);
    if (m !== null) {
      expect(title).toContain(
        `- id: meter\n    params: {symbol: ${m.symbol}, cells: ${m.cells}, value: ${m.value}}`,
      );
      expect(t.symbols.find((s) => s.id === m.symbol)?.kind).toBe('scatter');
    }
  });

  test('輪帶只用這一款的符號', () => {
    for (const reel of stripIds(t)) {
      expect(reel).toHaveLength(reel.filter((id) => id !== '').length);
      expect(reel.length).toBeGreaterThanOrEqual(t.rows);
    }
  });
});

/**
 * 款式資料已經合併、前端那張還沒合併的款式（只開在預備站，伺服器開得了、網頁的款式清單還沒有）。
 * 前端那張在 TITLES 加這一款時要同時從這裡刪掉，不然下面的測試會失敗。
 */
const FRONTEND_PENDING = new Set<string>();

// 新款式的資料夾有了、前端忘了登記時，玩家連不到那一款，網頁也不會報錯
test('每一款的資料夾都有呈現資料', () => {
  const dirs = new Set(Object.keys(files).map((k) => k.split('/')[4] ?? ''));
  const shown = TITLES.map((t) => t.id);
  expect(
    shown.filter((id) => FRONTEND_PENDING.has(id)),
    '前端已有的款式要從 FRONTEND_PENDING 刪掉',
  ).toEqual([]);
  expect(
    [...FRONTEND_PENDING].filter((id) => !dirs.has(id)),
    '沒有款式資料的不用等',
  ).toEqual([]);
  expect([...dirs].filter((id) => !FRONTEND_PENDING.has(id)).sort()).toEqual(shown.sort());
});

test('網址選款：沒有或不認得就是第一款', () => {
  expect(pickTitle('').id).toBe('neon-orchard');
  expect(pickTitle('?title=neon-orchard').id).toBe('neon-orchard');
  expect(pickTitle('?title=nope').id).toBe('neon-orchard');
  expect(pickTitle('?title=neon-quarry').id).toBe('neon-quarry');
  expect(symbolName(pickTitle('?title=neon-quarry'), 'WILD')).toBe('礦燈');
  expect(holdOf(pickTitle('?title=neon-geode'))?.symbol).toBe('CLUSTER');
  expect(cascadeOf(pickTitle('?title=neon-glacier'))?.maxDrops).toBe(50);
  expect(symbolName(pickTitle('?title=neon-glacier'), 'WILD')).toBe('冰晶');
  expect(meterOf(pickTitle('?title=neon-hive'))?.symbol).toBe('NECTAR');
  expect(meterOf(pickTitle('?title=neon-geode'))).toBeNull();
  expect(cascadeOf(pickTitle('?title=neon-hive'))).toBeNull();
  expect(symbolName(pickTitle(''), 'WILD')).toBe('百搭星');
  expect(symbolName(pickTitle(''), 'X')).toBe('X');
});
