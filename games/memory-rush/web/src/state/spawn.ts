// game-rules §5：生成排程是 (seed, tick) 的純函式，不受玩家行為影響。前端在驗牌時整局重算。
import {
  BOSS_PATHS,
  BOSS_TICKS,
  KINDS,
  Kind,
  MAX_MEMBER_OFFSET,
  NORMAL_PATHS,
  ROUND_TICKS,
  Stream,
  WAVE_INTERVAL,
  kindSpec,
} from '../shared/rules';
import { prf, uniformN } from './prf';

export interface Wave {
  readonly tick: number;
  readonly kind: number;
  readonly pathId: number;
  readonly count: number;
  readonly interval: number;
}

/** tick tw（10 的倍數）的波次參數。 */
function waveAt(seed: Uint8Array, tw: number): Wave {
  const w = BigInt(tw / WAVE_INTERVAL) * 8n;
  const u = uniformN(prf(seed, Stream.Spawn, w), 100);
  let kind: number = Kind.MemoryCard;
  let acc = 0;
  for (let k: number = Kind.MemoryCard; k <= Kind.Refurb; k++) {
    acc += KINDS[k - 1]?.weight ?? 0;
    if (u < acc) {
      kind = k;
      break;
    }
  }
  const spec = kindSpec(kind);
  const pathId = uniformN(prf(seed, Stream.Spawn, w + 1n), NORMAL_PATHS);
  const span = spec.maxCount - spec.minCount + 1;
  const count = spec.minCount + uniformN(prf(seed, Stream.Spawn, w + 2n), span);
  return { tick: tw, kind, pathId, count, interval: spec.interval };
}

/** 第 b 隻 Boss 的路徑（24–27）。 */
function bossPath(seed: Uint8Array, b: number): number {
  return NORMAL_PATHS + uniformN(prf(seed, Stream.Boss, BigInt(b)), BOSS_PATHS);
}

export interface ScheduledSpawn {
  /** 依進場順序從 1 起編號，等於伺服器的 target_id。 */
  readonly targetId: number;
  readonly tick: number;
  readonly kind: number;
  readonly pathId: number;
}

/**
 * 整局的生成序列（tick 0..1799），依 netcode §2 的順序：同 tick 內波次遞增、成員遞增，最後才是 Boss。
 */
export function spawnSchedule(seed: Uint8Array): ScheduledSpawn[] {
  const waves: Wave[] = [];
  for (let tw = 0; tw < ROUND_TICKS; tw += WAVE_INTERVAL) waves.push(waveAt(seed, tw));
  const out: ScheduledSpawn[] = [];
  let nextId = 1;
  for (let t = 0; t < ROUND_TICKS; t++) {
    const first = Math.max(t - MAX_MEMBER_OFFSET, 0);
    const firstWave = Math.ceil(first / WAVE_INTERVAL);
    for (let wi = firstWave; wi * WAVE_INTERVAL <= t; wi++) {
      const wv = waves[wi];
      if (wv === undefined) continue;
      for (let j = 0; j < wv.count; j++) {
        if (wv.tick + j * wv.interval === t) {
          out.push({ targetId: nextId++, tick: t, kind: wv.kind, pathId: wv.pathId });
        }
      }
    }
    const b = BOSS_TICKS.indexOf(t);
    if (b >= 0) {
      out.push({ targetId: nextId++, tick: t, kind: Kind.GPUBoss, pathId: bossPath(seed, b) });
    }
  }
  return out;
}
