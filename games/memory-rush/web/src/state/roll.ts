// game-rules §7：擊殺擲骰與翻新貨真假，只由 (seed, bullet_id / target_id) 決定。
// 命中判定只在伺服器（netcode §1），前端只在驗牌時重算這兩個抽樣。
import { REFURB_FAKE_PPM, Stream, kindSpec } from '../shared/rules';
import { ppm, prf } from './prf';

/** 擲骰值 r = ppm(prf(ROLL, bullet_id))。 */
export function rollValue(seed: Uint8Array, bulletId: number): number {
  return ppm(prf(seed, Stream.Roll, BigInt(bulletId)));
}

/** killed = r < 擊殺門檻[kind]。 */
export function rollKills(seed: Uint8Array, bulletId: number, kind: number): boolean {
  return rollValue(seed, bulletId) < kindSpec(kind).killPPM;
}

export function fakeValue(seed: Uint8Array, targetId: number): number {
  return ppm(prf(seed, Stream.Fake, BigInt(targetId)));
}

/** 翻新貨是否為假貨：ppm(prf(FAKE, target_id)) < 200 000。 */
export function isFake(seed: Uint8Array, targetId: number): boolean {
  return fakeValue(seed, targetId) < REFURB_FAKE_PPM;
}
