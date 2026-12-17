// 慶祝看板的級名對比（驗收 c-slots-fx F16）：漸層字的每一段對看板底色至少 3:1（WCAG 2.2 的 1.4.3，大字）。
// 顏色直接從樣式檔讀：換主題色或換級名的配色時，這裡會跟著量。
import { describe, expect, test } from 'vitest';
import base from './styles.css?raw';
import fx from './fx.css?raw';
import geode from './themes/neon-geode.css?raw';
import glacier from './themes/neon-glacier.css?raw';
import hive from './themes/neon-hive.css?raw';
import orchard from './themes/neon-orchard.css?raw';
import quarry from './themes/neon-quarry.css?raw';

type Rgb = readonly [number, number, number];

function one(css: string, re: RegExp, what: string): string {
  const v = re.exec(css)?.[1];
  if (v === undefined) throw new Error(`樣式裡找不到 ${what}`);
  return v;
}

const hex = (s: string): Rgb => [
  parseInt(s.slice(1, 3), 16),
  parseInt(s.slice(3, 5), 16),
  parseInt(s.slice(5, 7), 16),
];

const color = (css: string, name: string): Rgb =>
  hex(one(css, new RegExp(`\\n {2}${name}: (#[0-9a-f]{6});`), name));

const mix = (a: Rgb, b: Rgb, k: number): Rgb => [
  a[0] + (b[0] - a[0]) * k,
  a[1] + (b[1] - a[1]) * k,
  a[2] + (b[2] - a[2]) * k,
];

function luminance(c: Rgb): number {
  const [r, g, b] = c.map((v) => {
    const s = v / 255;
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * (r ?? 0) + 0.7152 * (g ?? 0) + 0.0722 * (b ?? 0);
}

function contrast(a: Rgb, b: Rgb): number {
  const [x, y] = [luminance(a), luminance(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/** 某一級的漸層兩端用哪兩個主題色；沒有另外寫的級用預設。 */
function ends(tier: string): readonly [string, string] {
  const at = tier === 'big' ? '\n.fx-board {' : `\n.fx[data-tier='${tier}'] .fx-board {`;
  const from = fx.indexOf(at);
  if (from < 0) throw new Error(`fx.css 沒有 ${tier} 的配色`);
  const body = fx.slice(from, fx.indexOf('\n}', from));
  return [
    one(body, /--fx-a: var\((--[a-z-]+)\);/, `${tier} 的 --fx-a`),
    one(body, /--fx-b: var\((--[a-z-]+)\);/, `${tier} 的 --fx-b`),
  ];
}

/** 看板底色最亮的情況：看板後面是純白（角色與晶屑畫在壓暗之上，不會被壓暗）。 */
function board(): Rgb {
  const k =
    Number(one(fx, /color-mix\(in srgb, var\(--panel\) (\d+)%, transparent\)/, '看板底')) / 100;
  return mix([255, 255, 255], color(base, '--panel'), k);
}

describe('級名的漸層對看板底色至少 3:1', () => {
  const themes = { orchard, quarry, geode, glacier, hive };
  test.each(
    Object.entries(themes).flatMap(([name, css]) =>
      ['big', 'mega', 'top'].map((tier) => [name, tier, css] as const),
    ),
  )('%s %s', (_, tier, css) => {
    const [a, b] = ends(tier);
    const steps = Array.from({ length: 21 }, (_v, i) =>
      contrast(mix(color(css, a), color(css, b), i / 20), board()),
    );
    expect(Math.min(...steps)).toBeGreaterThanOrEqual(3);
  });
});
