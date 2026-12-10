// 瀏覽器裡記住的東西：訪客憑證、每一款最後看過的局、換種子紀錄與上次暫停的局。存不了（隱私模式）就只在這一頁有效。
import type { Login } from '../net/codec';
import type { SeedRecord, SeedRecordState } from '../shared/domain';
import type { Mismatch, Settled } from '../state/game';

const SESSION = 'slots.session';
/** 每一款一個：未確認的局是各款分開的（game-rules §7）。 */
const PRESENTED = 'slots.presented';
/** 款式 id 對換種子紀錄（game-rules §2.1：以玩家與款式為鍵）；換訪客時清空，所以只存款式。 */
const SEEDS = 'slots.seeds';
/** 款式 id 對上次暫停的局。 */
const FLAGGED = 'slots.flagged';
/** 快到期的憑證不用：Hello 之後才過期沒關係，連線不會因此中斷。 */
const MARGIN_SEC = 60;

const memory = new Map<string, string>();

function read(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return memory.get(key) ?? null;
  }
}

function write(key: string, value: string): void {
  memory.set(key, value);
  try {
    localStorage.setItem(key, value);
  } catch {
    // 存不了就只留在記憶體。
  }
}

export function loadLogin(nowSec: number): Login | null {
  try {
    const v: unknown = JSON.parse(read(SESSION) ?? 'null');
    if (typeof v !== 'object' || v === null || !('token' in v) || !('expiresAt' in v)) return null;
    if (typeof v.token !== 'string' || typeof v.expiresAt !== 'number') return null;
    return v.expiresAt > nowSec + MARGIN_SEC ? { token: v.token, expiresAt: v.expiresAt } : null;
  } catch {
    return null;
  }
}

/** 換一個訪客：上一個訪客看過的局、換種子紀錄與暫停的局也不算數了。 */
export function saveLogin(l: Login): void {
  write(SESSION, JSON.stringify(l));
  write(PRESENTED, '');
  write(SEEDS, '');
  write(FLAGGED, '');
}

export function clearLogin(): void {
  write(SESSION, '');
}

export function loadPresented(titleId: string): string {
  const v = readMap(PRESENTED)[titleId];
  return typeof v === 'string' ? v : '';
}

export function savePresented(titleId: string, roundId: string): void {
  writeEntry(PRESENTED, titleId, roundId);
}

function readMap(key: string): Record<string, unknown> {
  try {
    const v: unknown = JSON.parse(read(key) ?? '{}');
    return typeof v === 'object' && v !== null ? (v as Record<string, unknown>) : {};
  } catch {
    return {};
  }
}

function writeEntry(key: string, title: string, value: unknown): void {
  const rest = Object.entries(readMap(key)).filter(([k]) => k !== title);
  write(key, JSON.stringify(Object.fromEntries(value === null ? rest : [...rest, [title, value]])));
}

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null;

const RECORD_STATES: readonly SeedRecordState[] = ['sent', 'activated', 'diverted', 'closed'];
const isRecordState = (v: unknown): v is SeedRecordState => RECORD_STATES.some((s) => s === v);

/** 讀不懂的紀錄（含舊格式只有「進行中或已結束」的）當成沒有紀錄。 */
export function loadSeedRecord(title: string): SeedRecord | null {
  const v = readMap(SEEDS)[title];
  if (!isObj(v)) return null;
  const { commit, clientSeed, version, before, state } = v;
  if (typeof commit !== 'string' || typeof clientSeed !== 'string') return null;
  if (typeof version !== 'string' || !isRecordState(state)) return null;
  if (before !== null && typeof before !== 'string') return null;
  return { commit, clientSeed, version, before, state };
}

export function saveSeedRecord(title: string, r: SeedRecord | null): void {
  writeEntry(SEEDS, title, r);
}

const MISMATCH: readonly Mismatch[] = ['lineBet', 'commit', 'totalBet', 'clientSeed', 'nonce'];

export function loadFlagged(title: string): Settled | null {
  const v = readMap(FLAGGED)[title];
  if (!isObj(v)) return null;
  const { reason, roundId, why, sent, got, charged, won } = v;
  if (reason !== 'settled' || typeof roundId !== 'string') return null;
  if (typeof sent !== 'number' || typeof got !== 'number') return null;
  if (typeof charged !== 'number' || typeof won !== 'number') return null;
  const w = MISMATCH.find((m) => m === why);
  if (w === undefined) return null;
  return { reason: 'settled', roundId, why: w, sent, got, charged, won };
}

export function saveFlagged(title: string, f: Settled | null): void {
  writeEntry(FLAGGED, title, f);
}
