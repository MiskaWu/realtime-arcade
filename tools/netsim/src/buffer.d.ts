// Playwright 的 WebSocketRoute 型別用到 Node 的 Buffer。這個套件不裝 @types/node（不為一個型別名加依賴），
// 只宣告 netsim 用到的形狀：原樣轉送的二進位訊息。
type Buffer = Uint8Array;
