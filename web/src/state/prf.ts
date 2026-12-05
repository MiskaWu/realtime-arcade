// game-rules §6：計數器式 PRF。每一次抽樣只由 (seed, stream, counter) 決定。
// prf = 大端 uint64( SHA-256( seed[32] ‖ stream[1] ‖ counter[8, 大端] )[0..8] )
import { sha256 } from '@noble/hashes/sha2.js';

const MASK64 = (1n << 64n) - 1n;
const input = new Uint8Array(41);
const inputView = new DataView(input.buffer);

export function prf(seed: Uint8Array, stream: number, counter: bigint): bigint {
  if (seed.length !== 32) throw new RangeError('seed 必須是 32 位元組');
  input.set(seed, 0);
  input[32] = stream;
  inputView.setBigUint64(33, counter & MASK64, false);
  const h = sha256(input);
  return new DataView(h.buffer, h.byteOffset, 8).getBigUint64(0, false);
}

/** (u × n) 的高 64 位元，即 [0, n) 的均勻抽樣。 */
export function uniform(u: bigint, n: bigint): bigint {
  return (u * n) >> 64n;
}

/** uniform 的 number 版本；n 必須 ≤ 2^53，結果 < n。 */
export function uniformN(u: bigint, n: number): number {
  return Number(uniform(u, BigInt(n)));
}

/** uniform(u, 1_000_000)，0 … 999 999。 */
export function ppm(u: bigint): number {
  return uniformN(u, 1_000_000);
}

/** 開局承諾 sha256(seed)。 */
export function commitOf(seed: Uint8Array): Uint8Array {
  return sha256(seed);
}

export function toHex(bytes: Uint8Array): string {
  let s = '';
  for (const b of bytes) s += b.toString(16).padStart(2, '0');
  return s;
}

export function fromHex(hex: string): Uint8Array {
  if (hex.length % 2 !== 0 || !/^[0-9a-fA-F]*$/.test(hex)) throw new Error('不是十六進位字串');
  const out = new Uint8Array(hex.length / 2);
  for (let i = 0; i < out.length; i++) out[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
  return out;
}
