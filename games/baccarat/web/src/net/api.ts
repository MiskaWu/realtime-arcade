// HTTPS API：application/x-protobuf。網址一律對服務根（瀏覽器的 document.baseURI）解析，
// 遊戲掛在 /baccarat/ 底下時請求才會留在前綴裡。
import type { GuestLogin } from './codec';
import { decodeGuestLoginResponse, encodeGuestLoginRequest } from './codec';

export type { GuestLogin } from './codec';

const PROTO = 'application/x-protobuf';
/** 相對參照，不以 / 開頭：以 / 開頭會跳回網站根目錄。 */
const GUEST_LOGIN = 'v1/auth/guest';

export type FetchFn = (input: string, init: RequestInit) => Promise<Response>;

/** 訪客登入；失敗就丟例外，由呼叫端退避重試。 */
export async function guestLogin(fetchFn: FetchFn, serviceRoot: string): Promise<GuestLogin> {
  const res = await fetchFn(new URL(GUEST_LOGIN, serviceRoot).toString(), {
    method: 'POST',
    headers: { 'Content-Type': PROTO, Accept: PROTO },
    body: new Blob([encodeGuestLoginRequest()]),
  });
  if (!res.ok) throw new Error(`登入失敗：HTTP ${String(res.status)}`);
  return decodeGuestLoginResponse(new Uint8Array(await res.arrayBuffer()));
}

/** ws_url 是相對參照或絕對網址；對服務根解析並把 http(s) 換成 ws(s)。 */
export function resolveWsUrl(wsUrl: string, serviceRoot: string): string {
  const u = new URL(wsUrl, serviceRoot);
  if (u.protocol === 'http:') u.protocol = 'ws:';
  else if (u.protocol === 'https:') u.protocol = 'wss:';
  return u.toString();
}
