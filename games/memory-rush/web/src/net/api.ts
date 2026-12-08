// HTTPS API（protocol.md §4）：預設 application/x-protobuf，Bearer token 放 Authorization 標頭。
// 網址一律對服務根解析（§4「網址的基準」）：瀏覽器的服務根是 document.baseURI，遊戲掛在 /memory-rush/ 底下時請求才會留在前綴裡。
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

/** API 路徑是相對參照，不以 / 開頭：以 / 開頭會跳回網站根目錄。 */
const GUEST_LOGIN = 'v1/auth/guest';
const JOIN_MATCH = 'v1/match/join';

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
  url: URL,
  body: Uint8Array,
  token?: string,
): Promise<Uint8Array> {
  const headers: Record<string, string> = { 'Content-Type': PROTO, Accept: PROTO };
  if (token !== undefined) headers['Authorization'] = `Bearer ${token}`;
  const res = await fetchFn(url.toString(), {
    method: 'POST',
    headers,
    body: new Blob([body.slice()]),
  });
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

/** serviceRoot：服務根（瀏覽器傳 document.baseURI）。 */
export async function guestLogin(
  fetchFn: FetchFn,
  serviceRoot: string,
  displayName: string,
): Promise<GuestLogin> {
  return decodeGuestLoginResponse(
    await post(fetchFn, new URL(GUEST_LOGIN, serviceRoot), encodeGuestLoginRequest(displayName)),
  );
}

/** 長輪詢配對（伺服器端上限 5 秒）。serviceRoot 同 guestLogin。 */
export async function joinMatch(
  fetchFn: FetchFn,
  serviceRoot: string,
  accessToken: string,
): Promise<JoinMatch> {
  return decodeJoinMatchResponse(
    await post(fetchFn, new URL(JOIN_MATCH, serviceRoot), encodeJoinMatchRequest(), accessToken),
  );
}

/** JoinMatchResponse.ws_url 是相對參照（伺服器給 v1/ws）或絕對網址；對服務根解析並把 http(s) 換成 ws(s)。 */
export function resolveWsUrl(wsUrl: string, serviceRoot: string): string {
  const u = new URL(wsUrl, serviceRoot);
  if (u.protocol === 'http:') u.protocol = 'ws:';
  else if (u.protocol === 'https:') u.protocol = 'wss:';
  return u.toString();
}
