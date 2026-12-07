// art-direction §12 占位幾何：以 Graphics 畫一次後 generateTexture 成貼圖，之後全部用 Sprite（frontend §7）。
// 尺寸與 §9 素材清單相同，換素材時不必改版面。
import { Container, Graphics, Text } from 'pixi.js';
import type { Renderer, Texture } from 'pixi.js';
import { C } from './palette';

export interface Textures {
  /** 以 kind − 1 為索引。 */
  readonly targets: readonly Texture[];
  readonly refurbHalo: Texture;
  readonly fan: Texture;
  readonly bullet: Texture;
  readonly cannonRing: Texture;
  readonly barrel: Texture;
  readonly spark: Texture;
  readonly shard: Texture;
  readonly ring: Texture;
  readonly warning: Texture;
  readonly background: Texture;
}

function memoryCard(): Graphics {
  const g = new Graphics();
  g.roundRect(0, 0, 56, 56, 4).fill(C.copper);
  // 右上切角 14 px（SD 卡式）：用底色蓋掉一角再描邊
  g.poly([42, 0, 56, 0, 56, 14]).fill(C.solder);
  g.poly([0, 0, 42, 0, 56, 14, 56, 56, 0, 56]).stroke({ width: 2, color: C.silk, alpha: 0.6 });
  for (let i = 0; i < 4; i++) g.rect(4, 10 + i * 10, 10, 4).fill(C.gold);
  return g;
}

function memoryModule(): Graphics {
  const g = new Graphics();
  g.rect(0, 0, 128, 40).fill(C.moduleBody).stroke({ width: 2, color: C.silk, alpha: 0.7 });
  for (let i = 0; i < 8; i++) g.rect(6 + i * 15, 8, 11, 14).fill(C.chip);
  g.rect(0, 34, 128, 6).fill(C.gold);
  g.rect(58, 34, 6, 6).fill(C.moduleBody); // 金手指缺口
  return g;
}

function ssd(): Graphics {
  const g = new Graphics();
  g.rect(0, 0, 112, 40).fill({ color: C.silk, alpha: 0.7 });
  g.circle(112, 20, 8).cut(); // 一端半圓缺口
  for (let i = 0; i < 3; i++) g.rect(14 + i * 30, 10, 22, 20).fill(C.chip);
  return g;
}

function refurb(): Container {
  const c = new Container();
  const g = memoryModule();
  c.addChild(g);
  const badge = new Graphics().circle(120, 6, 9).fill(C.refurb);
  c.addChild(badge);
  const q = new Text({
    text: '?',
    style: { fontFamily: 'sans-serif', fontSize: 14, fontWeight: '700', fill: C.silk },
  });
  q.anchor.set(0.5);
  q.position.set(120, 6);
  c.addChild(q);
  return c;
}

function refurbHalo(): Graphics {
  return new Graphics().roundRect(0, 0, 140, 52, 8).stroke({ width: 3, color: C.refurb });
}

function boss(): Graphics {
  const g = new Graphics();
  g.roundRect(0, 0, 300, 136, 6).fill(C.bossBody).stroke({ width: 3, color: C.silk, alpha: 0.5 });
  for (let i = 0; i < 14; i++) g.rect(8 + i * 20, 4, 10, 6).fill({ color: C.silk, alpha: 0.25 }); // 散熱鰭片
  g.circle(90, 64, 50).fill(C.solderDark);
  g.circle(210, 64, 50).fill(C.solderDark);
  g.rect(40, 126, 220, 10).fill(C.gold); // PCIe 金手指
  return g;
}

function fan(): Graphics {
  const g = new Graphics();
  g.circle(48, 48, 48).fill(C.fan);
  for (let i = 0; i < 7; i++) {
    const a = (i / 7) * Math.PI * 2;
    g.moveTo(48, 48)
      .lineTo(48 + Math.cos(a) * 44, 48 + Math.sin(a) * 44)
      .stroke({ width: 5, color: C.silk, alpha: 0.8 });
  }
  g.circle(48, 48, 10).fill(C.copper);
  return g;
}

function background(): Graphics {
  const g = new Graphics();
  g.rect(0, 0, 1600, 900).fill(C.solder);
  // 低對比的銅箔走線與焊點，讓精靈跳出來
  const traces: readonly (readonly number[])[] = [
    [0, 180, 260, 180, 320, 240, 720, 240],
    [1600, 300, 1300, 300, 1240, 360, 900, 360],
    [0, 640, 380, 640, 440, 580, 860, 580],
    [1600, 700, 1180, 700, 1120, 640, 980, 640],
    [800, 0, 800, 120, 860, 180, 860, 420],
  ];
  for (const t of traces) {
    g.poly([...t], false).stroke({ width: 4, color: C.copper, alpha: 0.18 });
    const x = t[t.length - 2] ?? 0;
    const y = t[t.length - 1] ?? 0;
    g.circle(x, y, 7).fill({ color: C.copper, alpha: 0.3 });
  }
  // 邊框畫在內側：外擴的筆畫會讓貼圖邊界超出 1600×900、整張位移
  g.rect(8, 8, 1584, 884).stroke({ width: 16, color: C.solderDark, alpha: 0.9 });
  return g;
}

export function createTextures(renderer: Renderer): Textures {
  const tex = (c: Container): Texture => {
    const t = renderer.generateTexture(c);
    c.destroy({ children: true });
    return t;
  };
  return {
    targets: [tex(memoryCard()), tex(memoryModule()), tex(ssd()), tex(refurb()), tex(boss())],
    refurbHalo: tex(refurbHalo()),
    fan: tex(fan()),
    bullet: tex(new Graphics().circle(6, 6, 6).fill(0xffffff)),
    cannonRing: tex(new Graphics().circle(40, 40, 36).stroke({ width: 8, color: 0xffffff })),
    barrel: tex(new Graphics().roundRect(0, 0, 24, 72, 4).fill(0xffffff)),
    spark: tex(new Graphics().rect(0, 0, 6, 6).fill(0xffffff)),
    shard: tex(new Graphics().poly([0, 0, 14, 3, 10, 14, 2, 10]).fill(0xffffff)),
    ring: tex(new Graphics().circle(32, 32, 30).stroke({ width: 4, color: 0xffffff })),
    warning: tex(new Graphics().rect(0, 0, 1600, 80).fill({ color: C.up, alpha: 0.85 })),
    background: tex(background()),
  };
}
