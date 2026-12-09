// Playwright 的截圖與附件型別用到 Node 的 Buffer。這個套件不裝 @types/node（不為一個型別名加依賴），
// 只宣告 uicheck 用到的形狀：截圖的位元組。
type Buffer = Uint8Array;
