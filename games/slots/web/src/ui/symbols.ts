// 符號圖：art/tools/slots.py build 輸出的 WebP（art-direction §8），每款一個資料夾、檔名是符號 id 的小寫；加一款就是加一個資料夾。
// 光暈不在圖裡（去背會留雜斑），由 ui/themes/<款式 id>.css 依每個符號的光暈色畫（§11）。
const URLS: Readonly<Record<string, string>> = import.meta.glob<string>(
  ['../assets/*/*.webp', '!../assets/*/bg*.webp'],
  { eager: true, import: 'default', query: '?url' },
);

const url = (titleId: string, id: string): string | undefined =>
  URLS[`../assets/${titleId}/${id.toLowerCase()}.webp`];

/** 一個符號。id 只來自款式資料或 hasSymbol 檢查過的伺服器訊息。 */
export function symbolImg(titleId: string, id: string): string {
  return `<img class="sym" src="${url(titleId, id) ?? ''}" alt="" data-s="${id}" draggable="false" decoding="async">`;
}

export function hasSymbol(titleId: string, id: string): boolean {
  return url(titleId, id) !== undefined;
}
