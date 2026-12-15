// L4 的固定玩家種子（games/slots/web/playwright.config.ts）：伺服器也用固定種子時，每一局的結果事先就算得出來。
// 只有測試建置（VITE_TEST_HOOK=1）的 main.ts 會呼叫；正式建置的條件是常數 false，這個模組整個不會打包進去。
const HEX32 = /^[0-9a-f]{32}$/;

/** 網址的 test_seed 是 32 位小寫十六進位時回傳它，否則回傳 null（照舊用隨機的玩家種子）。 */
export function testClientSeed(search: string): string | null {
  const v = new URLSearchParams(search).get('test_seed');
  return v !== null && HEX32.test(v) ? v : null;
}
