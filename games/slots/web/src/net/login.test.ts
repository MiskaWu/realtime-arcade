import { afterEach, describe, expect, test, vi } from 'vitest';
import { LoginFailed, guestLogin } from './login';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('訪客登入失敗分原因（#85 U2：不再永遠停在「連線中」）', () => {
  const failWith = async (fetchImpl: () => Promise<Response>) => {
    vi.stubGlobal('fetch', fetchImpl);
    return guestLogin('https://example.test/slots/').catch((e: unknown) => e);
  };

  test('連不到伺服器（沒有網路）', async () => {
    const e = await failWith(() => Promise.reject(new TypeError('Failed to fetch')));
    expect(e).toBeInstanceOf(LoginFailed);
    expect(e).toMatchObject({ reason: 'network' });
  });

  test('登入太頻繁', async () => {
    const e = await failWith(() => Promise.resolve(new Response(null, { status: 429 })));
    expect(e).toMatchObject({ reason: 'limited' });
  });

  test('伺服器的問題', async () => {
    const e = await failWith(() => Promise.resolve(new Response(null, { status: 503 })));
    expect(e).toMatchObject({ reason: 'server' });
  });
});
