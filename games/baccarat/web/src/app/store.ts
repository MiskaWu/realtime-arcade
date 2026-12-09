// 訪客 token 的保存：localStorage，讀寫失敗（無痕、被封鎖）就當沒有。
import type { GuestLogin } from '../net/api';
import type { TokenStore } from '../net/session';

const KEY = 'baccarat.login';

function parse(raw: string | null): GuestLogin | null {
  if (raw === null) return null;
  const v: unknown = JSON.parse(raw);
  if (typeof v !== 'object' || v === null) return null;
  if (!('accessToken' in v) || typeof v.accessToken !== 'string') return null;
  if (!('expiresAt' in v) || typeof v.expiresAt !== 'number') return null;
  if (!('wsUrl' in v) || typeof v.wsUrl !== 'string') return null;
  return { accessToken: v.accessToken, expiresAt: v.expiresAt, wsUrl: v.wsUrl };
}

/** 存不進去時留在記憶體裡，這次開頁還能重連。 */
export function browserTokenStore(): TokenStore {
  let memory: GuestLogin | null = null;
  return {
    load: () => {
      try {
        return parse(localStorage.getItem(KEY)) ?? memory;
      } catch {
        return memory;
      }
    },
    save: (login) => {
      memory = login;
      try {
        localStorage.setItem(KEY, JSON.stringify(login));
      } catch {
        // 存不進去：只留在記憶體
      }
    },
    clear: () => {
      memory = null;
      try {
        localStorage.removeItem(KEY);
      } catch {
        // 沒有儲存可用，也就沒有東西要清
      }
    },
  };
}
