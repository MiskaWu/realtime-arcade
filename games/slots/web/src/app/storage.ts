// 瀏覽器裡記住的東西：訪客憑證、換種子紀錄、送出過的玩家種子與上次暫停的局（localStorage），待決的局與最後看過的局（sessionStorage，每個分頁一份）。
// 存不了（隱私模式）就只在這一頁有效。
import type { Login } from '../net/codec';
import type { MeterState, SeedRecord, SeedRecordState } from '../shared/domain';
import { SENT_LIMIT, isClientSeed } from '../state/game';
import type { Inflight, Mismatch, Settled } from '../state/game';

const SESSION = 'slots.session';
/** 每一款一個：未確認的局是各款分開的（game-rules §7）。存在 sessionStorage（§2.1）：關分頁之後由 Welcome 帶回、以上一局結果呈現。 */
const PRESENTED = 'slots.presented';
/** 款式 id 對待決的局（§2.1 sessionStorage；第一版連同送出時的種子期，§2.4）。 */
const INFLIGHT = 'slots.inflight';
/** 款式 id 對換種子紀錄（game-rules §2.1：以玩家與款式為鍵）；換訪客時清空，所以只存款式。 */
const SEEDS = 'slots.seeds';
/**
 * 這個瀏覽器送出過的玩家種子（game-rules §2.4「§2.3 第 1 點的強制範圍」）：一份清單，不分款式、換訪客也不清，
 * 伺服器看到的是同一個瀏覽器送出的值。
 */
const SENT = 'slots.sent';
/** 款式 id 對上次暫停的局。 */
const FLAGGED = 'slots.flagged';
/** 款式 id 對這個瀏覽器最後看到的收集條（game-rules §9.4）。 */
const METER = 'slots.meter';
/** 快到期的憑證不用：Hello 之後才過期沒關係，連線不會因此中斷。 */
const MARGIN_SEC = 60;

type Area = 'local' | 'session';
const memory = new Map<string, string>();
const area = (a: Area): Storage => (a === 'local' ? localStorage : sessionStorage);

function read(key: string, a: Area = 'local'): string | null {
  try {
    return area(a).getItem(key);
  } catch {
    return memory.get(`${a}:${key}`) ?? null;
  }
}

function write(key: string, value: string, a: Area = 'local'): void {
  memory.set(`${a}:${key}`, value);
  try {
    area(a).setItem(key, value);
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

/** 換一個訪客：上一個訪客看過的局、待決的局、換種子紀錄與暫停的局也不算數了。 */
export function saveLogin(l: Login): void {
  write(SESSION, JSON.stringify(l));
  write(PRESENTED, '', 'session');
  write(INFLIGHT, '', 'session');
  write(SEEDS, '');
  write(FLAGGED, '');
  write(METER, '');
}

export function clearLogin(): void {
  write(SESSION, '');
}

export function loadPresented(titleId: string): string {
  const v = readMap(PRESENTED, 'session')[titleId];
  return typeof v === 'string' ? v : '';
}

export function savePresented(titleId: string, roundId: string): void {
  writeEntry(PRESENTED, titleId, roundId, 'session');
}

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null;

const isNum = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v);

/** 讀不懂的當成沒有：照關分頁處理（§7），不重送。 */
export function loadInflight(title: string): Inflight | null {
  const v = readMap(INFLIGHT, 'session')[title];
  if (!isObj(v) || !isObj(v['request']) || !isObj(v['seed'])) return null;
  const { type, roundId, lineBet, commit } = v['request'];
  if (
    type !== 'spin' ||
    typeof roundId !== 'string' ||
    !isNum(lineBet) ||
    typeof commit !== 'string'
  ) {
    return null;
  }
  const s = v['seed'];
  const { clientSeed, version, nextNonce } = s;
  if (typeof s['commit'] !== 'string' || typeof clientSeed !== 'string') return null;
  if (typeof version !== 'string' || !isNum(nextNonce)) return null;
  const betUnits = v['betUnits'];
  if (!isNum(betUnits) || betUnits <= 0) return null;
  return {
    request: { type: 'spin', roundId, lineBet, commit },
    seed: { commit: s['commit'], clientSeed, version, nextNonce },
    betUnits,
  };
}

export function saveInflight(title: string, p: Inflight | null): void {
  writeEntry(INFLIGHT, title, p, 'session');
}

function readMap(key: string, a: Area = 'local'): Record<string, unknown> {
  try {
    const v: unknown = JSON.parse(read(key, a) ?? '{}');
    return typeof v === 'object' && v !== null ? (v as Record<string, unknown>) : {};
  } catch {
    return {};
  }
}

function writeEntry(key: string, title: string, value: unknown, a: Area = 'local'): void {
  const rest = Object.entries(readMap(key, a)).filter(([k]) => k !== title);
  write(
    key,
    JSON.stringify(Object.fromEntries(value === null ? rest : [...rest, [title, value]])),
    a,
  );
}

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

/** 讀不懂的當成空的；格式不對的那一筆略過；超過上限只留最近的。 */
export function loadSent(): string[] {
  try {
    const v: unknown = JSON.parse(read(SENT) ?? '[]');
    if (!Array.isArray(v)) return [];
    return v
      .filter((x): x is string => typeof x === 'string' && isClientSeed(x))
      .slice(-SENT_LIMIT);
  } catch {
    return [];
  }
}

export function saveSent(list: readonly string[]): void {
  write(SENT, JSON.stringify(list));
}

/** 認得的不符原因：照 Mismatch 列表，型別擋住漏列（漏了，重新整理後那一次暫停的提示就讀不回來）。 */
const KNOWN: Readonly<Record<Mismatch, true>> = {
  lineBet: true,
  commit: true,
  totalBet: true,
  clientSeed: true,
  nonce: true,
  meter: true,
  meterChain: true,
};
export const MISMATCHES = Object.keys(KNOWN) as readonly Mismatch[];

export function loadFlagged(title: string): Settled | null {
  const v = readMap(FLAGGED)[title];
  if (!isObj(v)) return null;
  const { reason, roundId, why, sent, got, charged, won } = v;
  if (reason !== 'settled' || typeof roundId !== 'string') return null;
  if (typeof sent !== 'number' || typeof got !== 'number') return null;
  if (typeof charged !== 'number' || typeof won !== 'number') return null;
  const w = MISMATCHES.find((m) => m === why);
  if (w === undefined) return null;
  return { reason: 'settled', roundId, why: w, sent, got, charged, won };
}

export function saveFlagged(title: string, f: Settled | null): void {
  writeEntry(FLAGGED, title, f);
}

/** 這個瀏覽器最後看到的收集條；讀不懂的當成沒看過（Welcome 時不比）。 */
export function loadMeter(title: string): MeterState | null {
  const v = readMap(METER)[title];
  if (!isObj(v)) return null;
  const { cells, banked, lastRoundId } = v;
  if (!isNum(cells) || !isNum(banked) || cells < 0 || banked < 0) return null;
  if (typeof lastRoundId !== 'string') return null;
  return { cells, banked, lastRoundId };
}

export function saveMeter(title: string, m: MeterState): void {
  writeEntry(METER, title, m);
}
