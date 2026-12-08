// 搶記憶體 HUD 文字與圖形的對比檢查（UX 線設計稿的證據，不是遊戲程式）。
// 用法：node games/memory-rush/docs/design/contrast-check.mjs
// 顏色一律讀 theme-proposal.md 的 JSON。HUD 底板蓋在場地上，底下可能經過任何物件，所以每一對都取
// 「底板疊在各種場地物件上」的最差值；疊色後四捨五入到 sRGB 8 位元，和定稿 tokens.json 的算法相同。
// 對照組是 85% 半透明的底板：最差的情況是底下經過命中閃白（#FFFFFF），漲價紅只剩 3.11:1，檢查必須抓到它；
// 抓不到就整體失敗。
// 依據：09 U5（一般文字 4.5:1，大字與圖形 3:1）；art/styles/memory-rush/tokens.json 的 contrast.note。

import { isDirectRun, loadTheme } from './zones-check.mjs';

const C = loadTheme().color;

function parse(c) {
  let m = c.match(/^#([0-9a-f]{6})$/i);
  if (m) return { r: parseInt(m[1].slice(0, 2), 16), g: parseInt(m[1].slice(2, 4), 16), b: parseInt(m[1].slice(4, 6), 16), a: 1 };
  m = c.match(/^rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*(?:,\s*([\d.]+)\s*)?\)$/);
  if (m) return { r: +m[1], g: +m[2], b: +m[3], a: m[4] === undefined ? 1 : +m[4] };
  throw new Error(`看不懂的顏色：${c}`);
}
// 疊色結果四捨五入到 8 位元：畫面實際顯示的就是 8 位元的顏色。
const over = (top, under) => ({
  r: Math.round(top.r * top.a + under.r * (1 - top.a)),
  g: Math.round(top.g * top.a + under.g * (1 - top.a)),
  b: Math.round(top.b * top.a + under.b * (1 - top.a)),
  a: 1,
});
const lum = ({ r, g, b }) => {
  const f = (v) => {
    const x = v / 255;
    return x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
};
export const ratio = (a, b) => {
  const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
};

// 場地上會經過 HUD 底板下方的東西：場地底、各種物件的主色，以及命中閃白。
// 命中閃白是全場最亮的顏色（定稿 motion.hitFlash 的 120 ms 閃光，tokens.json 的 contrast.note 以它為最差例），
// 主題 JSON 沒有這個色鍵，所以寫死在這裡。
const UNDER = {
  場地底: C.field,
  命中閃白: '#FFFFFF',
  金色物件: C.gold,
  銅色物件: C.copper,
  白色物件: C.silkscreen,
  漲價紅特效: C.rise,
  跌價綠特效: C.fall,
  ...Object.fromEntries(Object.entries(C.seat).map(([k, v]) => [`座位色 ${k} 的子彈`, v])),
};

// [前景, 前景色, 門檻, 用途]；門檻 4.5 是一般文字，3 是圖形。
const PAIRS = [
  ['絲印白', C.silkscreen, 4.5, 'HUD 主要文字'],
  ['金手指', C.gold, 4.5, '籌碼數字'],
  ['漲價紅', C.rise, 4.5, '行情上漲（文字）'],
  ['跌價綠', C.fall, 4.5, '行情下跌（文字）'],
  ['銅箔', C.copper, 4.5, '承諾列的小字、面板外框'],
  ['可疑紫', C.suspicious, 4.5, '翻新貨標記'],
  ...Object.entries(C.seat).map(([k, v]) => [`座位色 ${k}`, v, 4.5, '名牌名稱']),
  ['停用字', C.bet.disabledText, 4.5, '停用的押注按鈕'],
  ['押注外框', C.bet.restBorder, 3, '押注按鈕外框（圖形）'],
  ['新聞外框（漲）', C.newsOutline.rise, 3, '新聞列外框（圖形）'],
  ['新聞外框（跌）', C.newsOutline.fall, 3, '新聞列外框（圖形）'],
];

export function worst(panel, fg) {
  let min = Infinity;
  let at = '';
  for (const [name, under] of Object.entries(UNDER)) {
    const bg = over(parse(panel), parse(under));
    const r = ratio(parse(fg), bg);
    if (r < min) [min, at] = [r, name];
  }
  return { min, at };
}

function main() {
  let failed = false;
  let n = 0;
  console.log(`HUD 底板：${C.hudPanel}（最差值取底板疊在 ${Object.keys(UNDER).length} 種場地物件上）`);
  for (const [name, fg, need, use] of PAIRS) {
    n++;
    const { min, at } = worst(C.hudPanel, fg);
    const ok = min >= need;
    if (!ok) failed = true;
    console.log(`${ok ? '通過' : '不足'}  ${name.padEnd(8)} 最差 ${min.toFixed(2)}（疊在${at}）  門檻 ${need}  ${use}`);
  }
  n++;
  const sel = ratio(parse(C.bet.selectedText), parse(C.bet.selectedFill));
  if (sel < 4.5) failed = true;
  console.log(`${sel >= 4.5 ? '通過' : '不足'}  選中的押注字（防焊漆暗疊金手指）${sel.toFixed(2)}  門檻 4.5`);

  // 對照組：85% 半透明的底板，漲價紅疊在命中閃白上只有 3.11:1，必須被抓到。
  const control = worst('rgba(8,36,39,0.85)', C.rise);
  const caught = control.min < 4.5;
  console.log(`對照組（85% 半透明底板的漲價紅）：最差 ${control.min.toFixed(2)}（疊在${control.at}），${caught ? '被抓到' : '沒有被抓到，檢查失去作用'}`);
  if (!caught) failed = true;

  console.log(`已檢查 ${n} 對`);
  if (n === 0) failed = true;
  console.log(failed ? '有對比不足或檢查失效' : '全部通過：HUD 文字 4.5:1、圖形 3:1 以上，對照組被抓到');
  return failed ? 1 : 0;
}

if (isDirectRun(import.meta.url)) process.exit(main());
