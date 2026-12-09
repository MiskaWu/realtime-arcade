// 瀏覽器裡記住的東西：訪客憑證與最後看過的局。存不了（隱私模式）就只在這一頁有效。
import type { Login } from '../net/codec';

const SESSION = 'slots.session';
const PRESENTED = 'slots.presented';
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

/** 換一個訪客：上一個訪客看過的局也不算數了。 */
export function saveLogin(l: Login): void {
  write(SESSION, JSON.stringify(l));
  write(PRESENTED, '');
}

export function clearLogin(): void {
  write(SESSION, '');
}

export function loadPresented(): string {
  return read(PRESENTED) ?? '';
}

export function savePresented(roundId: string): void {
  write(PRESENTED, roundId);
}
