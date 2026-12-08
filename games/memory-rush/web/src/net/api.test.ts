// HTTPS API 與 WebSocket 的網址都對服務根解析（protocol.md §4「網址的基準」）：
// 遊戲掛在 https://host/memory-rush/ 時，請求要留在前綴底下；在根目錄時和原本相同。
import { create, toBinary } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { GuestLoginResponseSchema, JoinMatchResponseSchema } from '../gen/memoryrush/v1/api_pb';
import { guestLogin, joinMatch, resolveWsUrl } from './api';
import type { FetchFn } from './api';

const loginBody = toBinary(
  GuestLoginResponseSchema,
  create(GuestLoginResponseSchema, { playerId: 'p', displayName: 'n', accessToken: 'tok' }),
);
const joinBody = toBinary(
  JoinMatchResponseSchema,
  create(JoinMatchResponseSchema, { roomId: 'r', seat: 1, wsUrl: 'v1/ws', roomToken: 'rt' }),
);

/** 記下每個請求的網址，依路徑回對應的本文。 */
function recorder(): { fetchFn: FetchFn; urls: string[] } {
  const urls: string[] = [];
  const fetchFn: FetchFn = (input) => {
    urls.push(input);
    const body = input.endsWith('/v1/auth/guest') ? loginBody : joinBody;
    return Promise.resolve(new Response(body.slice(), { status: 200 }));
  };
  return { fetchFn, urls };
}

describe('API 請求對服務根解析', () => {
  it.each([
    ['https://host/memory-rush/', 'https://host/memory-rush/'],
    ['https://host/memory-rush/?gallery=1#x', 'https://host/memory-rush/'],
    ['https://host/memory-rush/index.html', 'https://host/memory-rush/'],
    ['https://host/', 'https://host/'],
    ['http://127.0.0.1:18080/', 'http://127.0.0.1:18080/'],
  ])('頁面 %s → %sv1/…', async (page, root) => {
    const { fetchFn, urls } = recorder();
    const login = await guestLogin(fetchFn, page, 'n');
    const join = await joinMatch(fetchFn, page, login.accessToken);
    expect(urls).toEqual([`${root}v1/auth/guest`, `${root}v1/match/join`]);
    expect(join.wsUrl).toBe('v1/ws');
  });
});

describe('resolveWsUrl', () => {
  it.each([
    // 前綴底下：伺服器給的相對參照留在前綴裡
    ['v1/ws', 'https://host/memory-rush/', 'wss://host/memory-rush/v1/ws'],
    ['v1/ws', 'https://host/memory-rush/?gallery=1', 'wss://host/memory-rush/v1/ws'],
    // 根目錄：和原本相同；舊伺服器給的 /v1/ws 也連到同一處
    ['v1/ws', 'http://127.0.0.1:18080/', 'ws://127.0.0.1:18080/v1/ws'],
    ['/v1/ws', 'http://127.0.0.1:18080/', 'ws://127.0.0.1:18080/v1/ws'],
    ['/v1/ws', 'https://game.example/play?x=1', 'wss://game.example/v1/ws'],
    // 絕對網址照用，只換協定
    ['wss://other.example/v1/ws', 'https://host/memory-rush/', 'wss://other.example/v1/ws'],
    ['http://h:1/v1/ws', 'https://x/', 'ws://h:1/v1/ws'],
  ])('%s @ %s', (ws, root, want) => {
    expect(resolveWsUrl(ws, root)).toBe(want);
  });
});
