// HTTPS API（protocol.md §4）：預設 application/x-protobuf，Bearer token 放 Authorization 標頭。
import {
  decodeErrorBody,
  decodeGuestLoginResponse,
  decodeJoinMatchResponse,
  encodeGuestLoginRequest,
  encodeJoinMatchRequest,
} from './codec';
import type { GuestLogin, JoinMatch } from './codec';

export type { GuestLogin, JoinMatch } from './codec';

const PROTO = 'application/x-protobuf';

/** 非 2xx 回應。code 是 ErrorCode 數值（解不開本文時為 0）。 */
export class ApiError extends Error {
  override readonly name = 'ApiError';
  constructor(
    readonly status: number,
    readonly code: number,
    message: string,
    /** Retry-After 標頭（秒）；沒有為 null。 */
    readonly retryAfterSec: number | null,
  ) {
    super(message);
  }
}

export type FetchFn = (input: string, init: RequestInit) => Promise<Response>;

async function post(
  fetchFn: FetchFn,
  path: string,
  body: Uint8Array,
  token?: string,
): Promise<Uint8Array> {
  const headers: Record<string, string> = { 'Content-Type': PROTO, Accept: PROTO };
  if (token !== undefined) headers['Authorization'] = `Bearer ${token}`;
  const res = await fetchFn(path, { method: 'POST', headers, body: new Blob([body.slice()]) });
  const bytes = new Uint8Array(await res.arrayBuffer());
  if (!res.ok) {
    const err = decodeErrorBody(bytes);
    const ra = res.headers.get('Retry-After');
    throw new ApiError(
      res.status,
      err?.code ?? 0,
      err?.message ?? `HTTP ${String(res.status)}`,
      ra === null ? null : Number(ra),
    );
  }
  return bytes;
}

export async function guestLogin(fetchFn: FetchFn, displayName: string): Promise<GuestLogin> {
  return decodeGuestLoginResponse(
    await post(fetchFn, '/v1/auth/guest', encodeGuestLoginRequest(displayName)),
  );
}

/** 長輪詢配對（伺服器端上限 5 秒）。 */
export async function joinMatch(fetchFn: FetchFn, accessToken: string): Promise<JoinMatch> {
  return decodeJoinMatchResponse(
    await post(fetchFn, '/v1/match/join', encodeJoinMatchRequest(), accessToken),
  );
}

/** JoinMatchResponse.ws_url 可能是絕對網址或路徑；以頁面網址解析並把 http(s) 換成 ws(s)。 */
export function resolveWsUrl(wsUrl: string, pageHref: string): string {
  const u = new URL(wsUrl, pageHref);
  if (u.protocol === 'http:') u.protocol = 'ws:';
  else if (u.protocol === 'https:') u.protocol = 'wss:';
  return u.toString();
}
