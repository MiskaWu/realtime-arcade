// 訪客登入。網址一律對服務根（document.baseURI）解析，遊戲掛在 /slots/ 底下時請求才會留在前綴裡。
import type { LoginError } from '../shared/domain';
import { decodeLogin } from './codec';
import type { Login } from './codec';

const PROTO = 'application/x-protobuf';

/** 登入失敗，帶著畫面要說的原因（#85 U2）。 */
export class LoginFailed extends Error {
  constructor(readonly reason: Exclude<LoginError, ''>) {
    super(`登入失敗：${reason}`);
  }
}

export async function guestLogin(serviceRoot: string): Promise<Login> {
  let res: Response;
  try {
    res = await fetch(new URL('v1/auth/guest', serviceRoot), {
      method: 'POST',
      headers: { 'Content-Type': PROTO, Accept: PROTO },
      body: new Blob([]),
    });
  } catch {
    throw new LoginFailed('network'); // fetch 只在連不到伺服器時丟錯
  }
  if (res.status === 429) throw new LoginFailed('limited');
  if (!res.ok) throw new LoginFailed('server');
  try {
    return decodeLogin(new Uint8Array(await res.arrayBuffer()));
  } catch {
    throw new LoginFailed('server');
  }
}

export function wsUrl(serviceRoot: string): string {
  const u = new URL('v1/ws', serviceRoot);
  u.protocol = u.protocol === 'https:' ? 'wss:' : 'ws:';
  return u.toString();
}
