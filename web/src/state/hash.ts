// netcode §7：公開模擬狀態的 FNV-1a 64 雜湊，所有整數小端。
// 64 位元乘法拆成兩個 32 位元半部計算（不配置 BigInt），結果與 BigInt 版逐位元相同（hash.test.ts 以性質測試比對）。
import { NUM_KINDS } from '../shared/rules';
import type { MirrorState } from './model';

const TWO32 = 4294967296;
// offset basis 0xcbf29ce484222325
let hi = 0;
let lo = 0;

function reset(): void {
  hi = 0xcbf29ce4;
  lo = 0x84222325;
}

/** h = (h ^ b) × 0x100000001b3 mod 2^64 */
function byte(b: number): void {
  const l = (lo ^ (b & 0xff)) >>> 0;
  const prod = l * 0x1b3; // < 2^41，number 精確
  const carry = Math.floor(prod / TWO32);
  lo = prod >>> 0;
  hi = (Math.imul(hi, 0x1b3) + Math.imul(l, 0x100) + carry) >>> 0;
}

function u16(v: number): void {
  byte(v);
  byte(v >>> 8);
}

function u32(v: number): void {
  byte(v);
  byte(v >>> 8);
  byte(v >>> 16);
  byte(v >>> 24);
}

/** 0 ≤ v ≤ 2^53 的整數。 */
function u64(v: number): void {
  u32(v % TWO32);
  u32(Math.floor(v / TWO32));
}

function hex(): string {
  return hi.toString(16).padStart(8, '0') + lo.toString(16).padStart(8, '0');
}

/**
 * 依 netcode §7 的位元組排列算雜湊，回傳 16 位小寫十六進位。
 * lastClientSeq 不進雜湊：別人被拒的開火只通知本人，其他鏡像無從得知（lessons L-004）。
 */
export function stateHash(s: MirrorState): string {
  reset();
  byte(0x4d); // M
  byte(0x52); // R
  byte(0x48); // H
  byte(0x32); // 2
  u32(s.tick);
  byte(s.phase);
  for (const seat of s.seats) {
    u64(seat.chips);
    u64(seat.wagered);
    u64(seat.paidOut);
    for (let k = 0; k < NUM_KINDS; k++) u32(seat.inventory[k] ?? 0);
    u32(seat.nextFireTick);
    byte(seat.isBot ? 1 : 0);
  }
  u32(s.targets.length);
  for (const t of s.targets) {
    u32(t.id);
    byte(t.kind);
    u16(t.pathId);
    u32(t.spawnTick);
  }
  u32(s.bullets.length);
  for (const b of s.bullets) {
    u32(b.id);
    byte(b.seat);
    byte(b.bet);
    u16(b.angle);
    u32(b.fireTick);
    u32(b.clientSeq);
  }
  for (let k = 0; k < NUM_KINDS; k++) u32(s.prices[k] ?? 0);
  u32(s.nextTargetId);
  u32(s.nextBulletId);
  return hex();
}

/** 對任意位元組串算 FNV-1a 64（測試用：與 BigInt 參考實作比對）。 */
export function fnv1a64(bytes: Uint8Array): string {
  reset();
  for (const b of bytes) byte(b);
  return hex();
}

/** 最近 N 個 tick 的雜湊（netcode §12 hashAt）；固定容量環形緩衝，不配置記憶體。 */
export class HashHistory {
  private readonly ticks: Int32Array;
  private readonly hashes: string[];

  constructor(private readonly capacity = 200) {
    this.ticks = new Int32Array(capacity).fill(-1);
    this.hashes = new Array<string>(capacity).fill('');
  }

  record(tick: number, hash: string): void {
    const i = tick % this.capacity;
    this.ticks[i] = tick;
    this.hashes[i] = hash;
  }

  at(tick: number): string | null {
    const i = tick % this.capacity;
    return this.ticks[i] === tick ? (this.hashes[i] ?? null) : null;
  }

  clear(): void {
    this.ticks.fill(-1);
  }
}
