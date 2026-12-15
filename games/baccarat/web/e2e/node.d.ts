// tsconfig 沒有 Node 型別（types 只有 vite/client），也不為幾個型別名加 @types/node：e2e 只宣告用到的形狀。
// Playwright 的截圖回傳 Node 的 Buffer：當成位元組（和 tools/uicheck/src/buffer.d.ts 同一個做法，L-1000）。
type Buffer = Uint8Array;
/** 送二進位的框給瀏覽器時要 Node 的 Buffer：WebSocketRoute.send 收到 Uint8Array 會當成字串送出。 */
declare const Buffer: { from(bytes: Uint8Array): Uint8Array };

declare module 'node:zlib' {
  export function inflateSync(data: Uint8Array): Uint8Array;
}
