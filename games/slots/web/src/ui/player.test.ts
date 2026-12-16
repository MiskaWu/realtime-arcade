// 追加流程的播放介面（ui/player.ts）：主畫面只認介面與註冊表（ui/feature.ts），不認任何一種流程
// （AGENTS.md「老虎機機制……策略介面加註冊表」）。新增一種流程是加一個實作與註冊表的一列，不改主畫面。
import { expect, it } from 'vitest';
import { NEON_GEODE } from '../shared/titles/neon-geode';
import { NEON_GLACIER } from '../shared/titles/neon-glacier';
import { NEON_HIVE } from '../shared/titles/neon-hive';
import { NEON_ORCHARD } from '../shared/titles/neon-orchard';
import { NEON_QUARRY } from '../shared/titles/neon-quarry';
import { featurePlayer } from './feature';
import view from './view.ts?raw';

/** 一種流程自己的模組：播放的實作、文案、說明頁圖解。 */
const FLOW_MODULES = [
  './hold',
  './holdCopy',
  './holdHelp',
  './cascade',
  './cascadeCopy',
  './cascadeHelp',
  './hive',
  './hiveCopy',
  './meter',
];

it('主畫面不 import 任何一種追加流程的實作、文案或說明頁圖解，只透過註冊表取播放', () => {
  const imports = [...view.matchAll(/from '([^']+)'/g)].map((m) => m[1]);
  for (const m of FLOW_MODULES) expect(imports, `view.ts 不能直接 import ${m}`).not.toContain(m);
  expect(view, '算鎖定重轉每一轉的盤面是流程自己的事').not.toMatch(/\bholdPlan\b|\bHoldPlan\b/);
  expect(view, '算連消每一次掉落是流程自己的事').not.toMatch(/\bcascadePlan\b|\bCascadePlan\b/);
  expect(imports).toContain('./feature');
});

it('沒有追加流程的款式拿不到播放', () => {
  for (const t of [NEON_ORCHARD, NEON_QUARRY]) {
    expect(
      featurePlayer(t, () => false),
      t.id,
    ).toBeNull();
  }
  // 有追加流程的款式要建 DOM 元件，單元測試的環境沒有 DOM：第三、四、五款的播放由 L4 與截圖比對涵蓋
  expect(NEON_GEODE.feature?.kind).toBe('hold-respin');
  expect(NEON_GLACIER.feature?.kind).toBe('cascade');
  expect(NEON_HIVE.feature?.kind).toBe('meter');
});
