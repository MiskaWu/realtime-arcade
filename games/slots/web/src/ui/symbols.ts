// 符號的占位圖（程式畫的 SVG）。顏色由 styles.css 的 --<代碼>1、--<代碼>2、--<代碼>l 給；正式的圖定案後換掉這個檔。

const shade = (x: number, y: number, r: number): string =>
  `<path class="d" d="M${x - r * 0.72} ${y + r * 0.68}A${r} ${r} 0 0 0 ${x + r * 0.98} ${y - r * 0.1}A${r * 1.25} ${r * 1.25} 0 0 1 ${x - r * 0.72} ${y + r * 0.68}Z"/>`;

const ball = (x: number, y: number, r: number): string =>
  `<circle class="m" cx="${x}" cy="${y}" r="${r}"/>${shade(x, y, r * 0.9)}<circle class="h" cx="${x - r * 0.35}" cy="${y - r * 0.38}" r="${r * 0.2}"/>`;

const star = Array.from({ length: 10 }, (_, i) => {
  const a = -Math.PI / 2 + (i * Math.PI) / 5;
  const r = i % 2 === 1 ? 22 : 47;
  return `${(50 + r * Math.cos(a)).toFixed(1)},${(53 + r * Math.sin(a)).toFixed(1)}`;
}).join(' ');

const seven = 'M14 12H86V34C68 52 61 70 59 90H31C33 68 43 50 57 35H30V45H14Z';

const ART: Readonly<Record<string, string>> = {
  CHERRY: `<path class="st" d="M32 52C36 36 46 24 62 15M70 52C70 38 67 26 62 15"/><path class="lf" d="M62 15C70 3 86 4 92 14C84 25 70 24 62 15Z"/>${ball(30, 68, 21)}${ball(70, 70, 21)}`,
  LEMON: `<path class="m" d="M12 56C14 30 42 14 66 22C74 24 82 22 90 14C93 26 89 34 85 42C90 66 68 88 40 84C30 82 22 84 13 91C9 80 12 68 12 56Z"/><path class="d" d="M83 46C87 66 67 85 40 81C30 79 24 80 16 85C40 80 72 74 83 46Z"/><ellipse class="h" cx="36" cy="41" rx="11" ry="5" transform="rotate(-38 36 41)"/>`,
  PLUM: `<path class="st" d="M52 30C52 22 54 16 58 10"/><path class="lf" d="M57 18C66 6 82 8 88 18C78 28 64 27 57 18Z"/><ellipse class="m" cx="50" cy="60" rx="35" ry="32"/>${shade(50, 60, 31)}<path class="st" style="stroke:var(--l);stroke-width:3.5" d="M53 31C43 44 43 64 50 76"/><circle class="h" cx="30" cy="50" r="6"/>`,
  GRAPE: `<path class="st" d="M50 26V10"/><path class="lf" d="M50 18C60 4 78 6 84 14C76 26 60 27 50 18Z"/>${ball(26, 36, 14)}${ball(50, 34, 14)}${ball(74, 36, 14)}${ball(37, 55, 14)}${ball(63, 55, 14)}${ball(50, 74, 14)}`,
  MELON: `<g transform="rotate(-14 50 50)"><path class="m" d="M5 34A45 45 0 0 0 95 34Z"/><path class="d" d="M16 35A34 34 0 0 0 84 35Z"/><ellipse class="sd" cx="34" cy="45" rx="3" ry="4.6"/><ellipse class="sd" cx="50" cy="42" rx="3" ry="4.6"/><ellipse class="sd" cx="66" cy="45" rx="3" ry="4.6"/><ellipse class="sd" cx="42" cy="57" rx="3" ry="4.6"/><ellipse class="sd" cx="58" cy="57" rx="3" ry="4.6"/></g>`,
  BELL: `<circle class="m" cx="50" cy="83" r="9"/><path class="m" d="M50 10C56 10 58 14 58 18C74 22 78 40 79 57C80 67 84 71 90 78H10C16 71 20 67 21 57C22 40 26 22 42 18C42 14 44 10 50 10Z"/><path class="d" d="M60 22C73 27 75 42 76 57C77 67 80 70 84 75H64C72 62 70 38 60 22Z"/><path class="st" style="stroke:var(--hi);stroke-width:5" d="M33 56C34 44 36 36 41 30"/>`,
  SEVEN: `<path class="d" transform="translate(5 5)" d="${seven}"/><path class="m" d="${seven}"/><path class="h" d="M21 19H78V24H21Z"/>`,
  WILD: `<polygon class="m" points="${star}"/><rect class="sd" x="10" y="43" width="80" height="27" rx="7"/><text x="50" y="64" text-anchor="middle" font-size="22" font-weight="800" letter-spacing="3" style="fill:var(--a)">百搭</text>`,
};

/** 放進頁面一次的符號定義。 */
export const SYMBOL_DEFS = `<svg width="0" height="0" style="position:absolute" aria-hidden="true"><defs>${Object.entries(
  ART,
)
  .map(
    ([id, art]) =>
      `<symbol id="s-${id}" viewBox="0 0 100 100" overflow="visible"><g style="--a:var(--${id}1);--b:var(--${id}2);--l:var(--${id}l)">${art}</g></symbol>`,
  )
  .join('')}</defs></svg>`;

/** 一個符號。id 只來自款式資料或 hasSymbol 檢查過的伺服器訊息。 */
export function symbolSvg(id: string): string {
  return `<svg viewBox="0 0 100 100" aria-hidden="true"><use href="#s-${id}"/></svg>`;
}

export function hasSymbol(id: string): boolean {
  return Object.hasOwn(ART, id);
}
