// 字的對比（RULES.md「UI 門檻」：一般文字 4.5:1，大字 3:1；WCAG 2.2 的 1.4.3）。不加套件：
// 頁面告訴我們每段字的位置與字級；顏色用截圖量：截兩張，一張照常、一張只把字的筆畫藏起來
// （-webkit-text-fill-color，版面不動；兩張都拿掉字的陰影，陰影不算對比）。兩張不同的像素是筆畫：
// 字色取差最多的那一成（筆畫的實心部分）畫出來的亮度中位數，對每個筆畫像素藏掉筆畫後的底色算對比，取最差的 1%。
// 絨布、籌碼是貼圖，底色不是一個值；整塊調淡（opacity）、濾鏡、混色都已經在畫出來的顏色裡，不用另外推算。
// 邊緣的反鋸齒是字色和底色的混合，不拿來當字色（16px 的筆畫只有 2–3 像素寬，七成覆蓋的像素會把對比算低一截）。
// 和 art/tools/baccarat.py check 的「白字對絨布最亮 1%」同一個量法。
import { inflateSync } from 'node:zlib';
import type { Page } from '@playwright/test';
import { resumeAnimations, settleAnimations } from './helpers';

/** 最差的 1% 像素；邊緣的反鋸齒和貼圖的零星亮點不會一個像素就決定結果。 */
const WORST_SHARE = 0.01;
/** 兩張截圖 RGB 差的總和超過這個值，才算筆畫蓋到的像素（排除壓縮與次像素的雜訊）。 */
const STROKE_DIFF = 24;
/** 筆畫的實心部分：差最多的那一成像素。 */
const CORE_SHARE = 0.1;
/** 大字：24px 以上，或粗體（700 以上）18.66px 以上（WCAG 的 18pt、14pt 粗體）。 */
const LARGE_PX = 24;
const LARGE_BOLD_PX = 18.66;
const NEED_NORMAL = 4.5;
const NEED_LARGE = 3;

interface Run {
  readonly text: string;
  /** 字的顏色（0–255）與顏色的 alpha：截圖量不到筆畫（字和底色幾乎一樣）時，改用它算。 */
  readonly rgb: readonly [number, number, number];
  readonly alpha: number;
  /** 實際字級（CSS 字級乘上縮放）。 */
  readonly px: number;
  readonly bold: boolean;
  /** 字所在的外框（CSS 像素，已裁到視窗內）。 */
  readonly rects: readonly { x: number; y: number; w: number; h: number }[];
}

/** 頁面裡：列出看得見、沒被鎖住、沒停用的每段字。 */
function collectRuns(): Run[] {
  const runs: Run[] = [];
  const vw = window.innerWidth;
  const vh = window.innerHeight;
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n = walker.nextNode(); n !== null; n = walker.nextNode()) {
    const text = (n.textContent ?? '').replace(/\s+/g, ' ').trim();
    const el = n.parentElement;
    if (text === '' || el === null) continue;
    if (el.closest('[inert], button:disabled, [hidden]') !== null) continue;
    if (!el.checkVisibility({ opacityProperty: true, visibilityProperty: true })) continue;
    const cs = getComputedStyle(el);
    const m = /rgba?\(([\d.]+),?\s*([\d.]+),?\s*([\d.]+)(?:,?\s*\/?\s*([\d.]+)(%?))?\)/.exec(
      cs.color,
    );
    if (m === null) continue;
    const alpha = m[4] === undefined ? 1 : Number(m[4]) / (m[5] === '%' ? 100 : 1);
    if (alpha <= 0) continue;
    const range = document.createRange();
    range.selectNodeContents(n);
    const rects = Array.from(range.getClientRects())
      .map((r) => {
        const x = Math.max(0, r.left);
        const y = Math.max(0, r.top);
        return { x, y, w: Math.min(vw, r.right) - x, h: Math.min(vh, r.bottom) - y };
      })
      .filter((r) => r.w >= 1 && r.h >= 1);
    if (rects.length === 0) continue;
    const box = el.getBoundingClientRect();
    const scale = el.offsetHeight > 0 ? box.height / el.offsetHeight : 1;
    runs.push({
      text,
      rgb: [Number(m[1]), Number(m[2]), Number(m[3])],
      alpha,
      px: parseFloat(cs.fontSize) * scale,
      bold: Number(cs.fontWeight) >= 700,
      rects,
    });
  }
  return runs;
}

interface Raster {
  readonly w: number;
  readonly h: number;
  /** RGBA，一個像素 4 個位元組。 */
  readonly px: Uint8Array;
}

/** Playwright 的截圖是 8 位元、不交錯的 RGB 或 RGBA PNG；只解這一種。 */
function decodePng(png: Uint8Array): Raster {
  const dv = new DataView(png.buffer, png.byteOffset, png.byteLength);
  let w = 0;
  let h = 0;
  let channels = 0;
  const idat: Uint8Array[] = [];
  for (let pos = 8; pos < png.byteLength;) {
    const len = dv.getUint32(pos);
    const kind = String.fromCharCode(...png.subarray(pos + 4, pos + 8));
    if (kind === 'IHDR') {
      w = dv.getUint32(pos + 8);
      h = dv.getUint32(pos + 12);
      const depth = dv.getUint8(pos + 16);
      const type = dv.getUint8(pos + 17);
      if (depth !== 8 || (type !== 2 && type !== 6) || dv.getUint8(pos + 20) !== 0) {
        throw new Error(
          `截圖的 PNG 格式沒預期到：位元深度 ${String(depth)}、色彩類型 ${String(type)}`,
        );
      }
      channels = type === 6 ? 4 : 3;
    } else if (kind === 'IDAT') {
      idat.push(png.subarray(pos + 8, pos + 8 + len));
    } else if (kind === 'IEND') {
      break;
    }
    pos += 12 + len;
  }
  const all = new Uint8Array(idat.reduce((s, c) => s + c.byteLength, 0));
  idat.reduce((at, c) => (all.set(c, at), at + c.byteLength), 0);
  const raw = new Uint8Array(inflateSync(all));
  const stride = w * channels;
  const px = new Uint8Array(w * h * 4);
  let prev = new Uint8Array(stride);
  for (let y = 0; y < h; y++) {
    const filter = raw[y * (stride + 1)] ?? 0;
    const line = raw.subarray(y * (stride + 1) + 1, (y + 1) * (stride + 1));
    const cur = new Uint8Array(stride);
    for (let i = 0; i < stride; i++) {
      const x = line[i] ?? 0;
      const a = i >= channels ? (cur[i - channels] ?? 0) : 0;
      const b = prev[i] ?? 0;
      const c = i >= channels ? (prev[i - channels] ?? 0) : 0;
      const p = a + b - c;
      const pa = Math.abs(p - a);
      const pb = Math.abs(p - b);
      const pc = Math.abs(p - c);
      const paeth = pa <= pb && pa <= pc ? a : pb <= pc ? b : c;
      const add = [0, a, b, Math.floor((a + b) / 2), paeth][filter] ?? 0;
      cur[i] = (x + add) % 256;
    }
    for (let i = 0; i < w; i++) {
      for (let k = 0; k < 3; k++) px[(y * w + i) * 4 + k] = cur[i * channels + k] ?? 0;
      px[(y * w + i) * 4 + 3] = 255;
    }
    prev = cur;
  }
  return { w, h, px };
}

/** sRGB 的相對亮度（WCAG 2.2）。 */
function luminance(r: number, g: number, b: number): number {
  const lin = (v: number) => {
    const c = v / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

function ratio(l1: number, l2: number): number {
  return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
}

/** 某一點的亮度。 */
function lumAt(r: Raster, o: number): number {
  return luminance(r.px[o] ?? 0, r.px[o + 1] ?? 0, r.px[o + 2] ?? 0);
}

/** 一組對比裡最差的 1%。 */
function worst(found: number[]): number {
  if (found.length === 0) return Infinity;
  found.sort((a, b) => a - b);
  return found[Math.floor(found.length * WORST_SHARE)] ?? Infinity;
}

/**
 * 一段字：筆畫實心部分畫出來的亮度（中位數），對每個筆畫像素藏掉筆畫後的底色，取最差的 1%。
 * 截圖量不到筆畫（字色和底色幾乎一樣、看不見）時，改用字的顏色對外框裡的底色算：看不見的字照樣不合格。
 */
function worstRatio(run: Run, bg: Raster, withText: Raster): number {
  const strokes: { o: number; d: number }[] = [];
  const box: number[] = [];
  for (const r of run.rects) {
    for (let y = Math.floor(r.y); y < Math.min(bg.h, Math.ceil(r.y + r.h)); y++) {
      for (let x = Math.floor(r.x); x < Math.min(bg.w, Math.ceil(r.x + r.w)); x++) {
        const o = (y * bg.w + x) * 4;
        box.push(o);
        let d = 0;
        for (let k = 0; k < 3; k++) d += Math.abs((bg.px[o + k] ?? 0) - (withText.px[o + k] ?? 0));
        if (d > STROKE_DIFF) strokes.push({ o, d });
      }
    }
  }
  if (strokes.length === 0) {
    const [tr, tg, tb] = run.rgb;
    const mix = (t: number, u = 0) => run.alpha * t + (1 - run.alpha) * u;
    return worst(
      box.map((o) =>
        ratio(
          luminance(mix(tr, bg.px[o]), mix(tg, bg.px[o + 1]), mix(tb, bg.px[o + 2])),
          lumAt(bg, o),
        ),
      ),
    );
  }
  const core = [...strokes]
    .sort((a, b) => b.d - a.d)
    .slice(0, Math.max(1, Math.ceil(strokes.length * CORE_SHARE)))
    .map((s) => lumAt(withText, s.o))
    .sort((a, b) => a - b);
  const text = core[Math.floor(core.length / 2)] ?? 0;
  return worst(strokes.map((s) => ratio(text, lumAt(bg, s.o))));
}

/** 目前畫面上對比不夠的字，一段一行；空的就是全部合格。量的時候畫面停住（settleAnimations），兩張截圖是同一個畫面。 */
export async function contrastMisses(page: Page): Promise<string[]> {
  await page.evaluate(settleAnimations);
  const runs = await page.evaluate(collectRuns);
  const shoot = async (css: string): Promise<Raster> => {
    const tag = await page.addStyleTag({ content: `* { ${css} }` });
    const png = await page.screenshot({ scale: 'css', caret: 'hide' });
    await tag.evaluate((el) => {
      if (el instanceof Element) el.remove();
    });
    return decodePng(png);
  };
  const withText = await shoot('text-shadow: none !important;');
  const bg = await shoot(
    'text-shadow: none !important; -webkit-text-fill-color: transparent !important;',
  );
  await page.evaluate(resumeAnimations);
  const misses: string[] = [];
  for (const run of runs) {
    const large = run.px >= LARGE_PX || (run.bold && run.px >= LARGE_BOLD_PX);
    const need = large ? NEED_LARGE : NEED_NORMAL;
    const got = worstRatio(run, bg, withText);
    if (got < need) {
      misses.push(
        `「${run.text.slice(0, 24)}」對比 ${got.toFixed(2)}:1，至少 ${String(need)}（字 ${run.px.toFixed(1)}px${run.bold ? '、粗體' : ''}）`,
      );
    }
  }
  return misses;
}
