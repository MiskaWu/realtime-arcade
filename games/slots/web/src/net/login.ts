// 訪客登入。網址一律對服務根（document.baseURI）解析，遊戲掛在 /slots/ 底下時請求才會留在前綴裡。
import { decodeLogin } from './codec';
import type { Login } from './codec';

const PROTO = 'application/x-protobuf';

export async function guestLogin(serviceRoot: string): Promise<Login> {
  const res = await fetch(new URL('v1/auth/guest', serviceRoot), {
    method: 'POST',
    headers: { 'Content-Type': PROTO, Accept: PROTO },
    body: new Blob([]),
  });
  if (!res.ok) throw new Error(`登入失敗：HTTP ${res.status}`);
  return decodeLogin(new Uint8Array(await res.arrayBuffer()));
}

export function wsUrl(serviceRoot: string): string {
  const u = new URL('v1/ws', serviceRoot);
  u.protocol = u.protocol === 'https:' ? 'wss:' : 'ws:';
  return u.toString();
}
