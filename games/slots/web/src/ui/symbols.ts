// 符號圖：art/tools/slots.py build 輸出的 WebP（art-direction §8），每款一個資料夾、檔名是符號 id 的小寫；加一款就是加一個資料夾。
// 同一個資料夾裡的背景（bg*）與慶祝用的圖（fx-*，ui/celebrate.ts）不是符號。
// 光暈不在圖裡（去背會留雜斑），由 ui/themes/<款式 id>.css 依每個符號的光暈色畫（§11）。
const URLS: Readonly<Record<string, string>> = import.meta.glob<string>(
  ['../assets/*/*.webp', '!../assets/*/bg*.webp', '!../assets/*/fx-*.webp'],
  { eager: true, import: 'default', query: '?url' },
);

const url = (titleId: string, id: string): string | undefined =>
  URLS[`../assets/${titleId}/${id.toLowerCase()}.webp`];

/** 一個符號。id 只來自款式資料，或 net/codec 核對過是這一款符號的伺服器訊息；每個符號都有圖由 symbols.test.ts 擋。 */
export function symbolImg(titleId: string, id: string): string {
  // 主題的光暈選擇器寫大寫（[data-s='WILD']），找圖用小寫檔名：兩邊都從同一個大寫 id 來，大小寫不會岔開。
  const key = id.toUpperCase();
  return `<img class="sym" src="${url(titleId, key) ?? ''}" alt="" data-s="${key}" draggable="false" decoding="async">`;
}

export function hasSymbol(titleId: string, id: string): boolean {
  return url(titleId, id) !== undefined;
}
