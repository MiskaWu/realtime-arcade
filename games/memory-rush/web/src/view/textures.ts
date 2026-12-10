// 貼圖：AI 生成素材的圖集與背景（art-direction §9；art/memory-rush/README.md 有來源與審查紀錄），
// 加上三張程式繪製的小圖：子彈（A12，§10 指定程式繪製）、命中圈、被拒的灰煙，以及翻新貨的「?」角標（§8 色彩以外的標示）。
// 圖集由 art/tools/memrush.py 產生。@1x 開局就載；低階裝置判定後換 @0.5x（frontend §10），就地換掉同一批貼圖，
// 所有精靈不用重新指定貼圖。
import { Container, Graphics, ImageSource, Spritesheet, Text, Texture } from 'pixi.js';
import type { Renderer, SpritesheetData } from 'pixi.js';
import atlas1xData from '../assets/atlas-1x.json';
import atlas05Url from '../assets/atlas-0.5x.png?url';
import atlas1xUrl from '../assets/atlas-1x.png?url';
import board05Url from '../assets/board-0.5x.webp?url';
import board1xUrl from '../assets/board-1x.webp?url';
import warning05Url from '../assets/boss-warning-0.5x.webp?url';
import warning1xUrl from '../assets/boss-warning-1x.webp?url';
import { FRAME, FRAME_GROUPS, TARGET_FRAMES } from './frames';
import { C } from './palette';

export interface Textures {
  /** 以 kind − 1 為索引。 */
  readonly targets: readonly Texture[];
  /** 受擊白，以 kind − 1 為索引。 */
  readonly targetsWhite: readonly Texture[];
  readonly bossDamaged: Texture;
  readonly ssdGhost: Texture;
  /** 光暈明滅 4 格。 */
  readonly refurbHalo: readonly Texture[];
  /** 減少動態時的靜態虛線外框（§8）。 */
  readonly refurbDash: Texture;
  readonly refurbBadge: Texture;
  readonly fan: Texture;
  /** 砲台底座，以座位為索引（座位色的環）。 */
  readonly turret: readonly Texture[];
  readonly turretSelf: Texture;
  readonly barrel: Texture;
  readonly muzzle: readonly Texture[];
  readonly sparks: readonly Texture[];
  readonly shards: readonly Texture[];
  readonly coins: readonly Texture[];
  readonly bullet: Texture;
  readonly ring: Texture;
  readonly puff: Texture;
  readonly warning: Texture;
  readonly background: Texture;
}

/**
 * 載入一張圖成貼圖。不用 PixiJS 的 Assets：它會把整套載入器、快取與格式偵測打包進首次載入的 JS
 * （實測多 9 KB gzip，超過打包預算）。resolution 是這張圖每個邏輯像素對應幾個實際像素。
 */
async function loadTexture(url: string, resolution: number): Promise<Texture> {
  const res = await fetch(url);
  if (!res.ok) throw new Error(`載入 ${url} 失敗：${String(res.status)}`);
  const resource = await createImageBitmap(await res.blob());
  return new Texture({
    source: new ImageSource({ resource, resolution, alphaMode: 'premultiply-alpha-on-upload' }),
  });
}

async function loadSheet(url: string, data: SpritesheetData): Promise<Spritesheet> {
  const sheet = new Spritesheet(await loadTexture(url, 1), data);
  await sheet.parse();
  return sheet;
}

function pick(sheet: Spritesheet, name: string): Texture {
  const t = sheet.textures[name];
  if (t === undefined) throw new Error(`圖集缺少格子 ${name}`);
  // 換圖集時就地改這張貼圖，用到它的精靈會跟著更新
  t.dynamic = true;
  return t;
}

/** 把 dst 換成 src 的內容（同一個邏輯尺寸），用到 dst 的精靈會收到更新。 */
function swapInPlace(dst: Texture, src: Texture): void {
  dst.source = src.source;
  dst.frame.copyFrom(src.frame);
  dst.orig.copyFrom(src.orig);
  dst.update();
}

/** 翻新貨的「?」角標（§8 色彩以外的辨識）：直徑 30，手機橫向縮小後問號仍有約 8 CSS px 高。 */
function refurbBadge(): Container {
  const c = new Container();
  c.addChild(
    new Graphics().circle(15, 15, 15).fill(C.refurb).stroke({ width: 3, color: C.solderDark }),
  );
  const q = new Text({
    text: '?',
    style: { fontFamily: 'sans-serif', fontSize: 24, fontWeight: '800', fill: C.silk },
  });
  q.anchor.set(0.5);
  q.position.set(15, 15.5);
  c.addChild(q);
  return c;
}

export class GameTextures implements Textures {
  readonly targets: readonly Texture[];
  readonly targetsWhite: readonly Texture[];
  readonly bossDamaged: Texture;
  readonly ssdGhost: Texture;
  readonly refurbHalo: readonly Texture[];
  readonly refurbDash: Texture;
  readonly refurbBadge: Texture;
  readonly fan: Texture;
  readonly turret: readonly Texture[];
  readonly turretSelf: Texture;
  readonly barrel: Texture;
  readonly muzzle: readonly Texture[];
  readonly sparks: readonly Texture[];
  readonly shards: readonly Texture[];
  readonly coins: readonly Texture[];
  readonly bullet: Texture;
  readonly ring: Texture;
  readonly puff: Texture;
  readonly warning: Texture;
  readonly background: Texture;
  private lowRes = false;

  private constructor(
    sheet: Spritesheet,
    background: Texture,
    warning: Texture,
    renderer: Renderer,
  ) {
    const p = (n: string): Texture => pick(sheet, n);
    this.targets = TARGET_FRAMES.map(p);
    this.targetsWhite = FRAME_GROUPS.targetsWhite.map(p);
    this.bossDamaged = p(FRAME.bossDamaged);
    this.ssdGhost = p(FRAME.ssdGhost);
    this.refurbHalo = FRAME_GROUPS.refurbHalo.map(p);
    this.refurbDash = p(FRAME.refurbDash);
    this.fan = p(FRAME.fan);
    this.turret = FRAME_GROUPS.turret.map(p);
    this.turretSelf = p(FRAME.turretSelf);
    this.barrel = p(FRAME.barrel);
    this.muzzle = FRAME_GROUPS.muzzle.map(p);
    this.sparks = FRAME_GROUPS.sparks.map(p);
    this.shards = FRAME_GROUPS.shards.map(p);
    this.coins = FRAME_GROUPS.coins.map(p);
    background.dynamic = true;
    warning.dynamic = true;
    this.background = background;
    this.warning = warning;

    const tex = (c: Container): Texture => {
      const t = renderer.generateTexture(c);
      c.destroy({ children: true });
      return t;
    };
    this.refurbBadge = tex(refurbBadge());
    this.bullet = tex(new Graphics().circle(6, 6, 6).fill(0xffffff));
    this.ring = tex(new Graphics().circle(32, 32, 30).stroke({ width: 4, color: 0xffffff }));
    this.puff = tex(new Graphics().circle(8, 8, 8).fill({ color: 0xffffff, alpha: 0.6 }));
  }

  static async load(renderer: Renderer): Promise<GameTextures> {
    const [sheet, background, warning] = await Promise.all([
      loadSheet(atlas1xUrl, atlas1xData),
      loadTexture(board1xUrl, 1),
      loadTexture(warning1xUrl, 1),
    ]);
    return new GameTextures(sheet, background, warning, renderer);
  }

  /** 低階裝置：換成 @0.5x 的圖集、背景與警告條（frontend §10）。只換一次。 */
  async useLowRes(): Promise<void> {
    if (this.lowRes) return;
    this.lowRes = true;
    const { default: data } = await import('../assets/atlas-0.5x.json');
    const [half, background, warning] = await Promise.all([
      loadSheet(atlas05Url, data),
      loadTexture(board05Url, 0.5),
      loadTexture(warning05Url, 0.5),
    ]);
    const swap = (dst: readonly Texture[], names: readonly string[]): void => {
      names.forEach((n, i) => {
        const d = dst[i];
        if (d !== undefined) swapInPlace(d, pick(half, n));
      });
    };
    swap(this.targets, TARGET_FRAMES);
    swap(this.targetsWhite, FRAME_GROUPS.targetsWhite);
    swap(this.refurbHalo, FRAME_GROUPS.refurbHalo);
    swap(this.turret, FRAME_GROUPS.turret);
    swap(this.muzzle, FRAME_GROUPS.muzzle);
    swap(this.sparks, FRAME_GROUPS.sparks);
    swap(this.shards, FRAME_GROUPS.shards);
    swap(this.coins, FRAME_GROUPS.coins);
    swap(
      [this.bossDamaged, this.ssdGhost, this.refurbDash, this.fan, this.turretSelf, this.barrel],
      [
        FRAME.bossDamaged,
        FRAME.ssdGhost,
        FRAME.refurbDash,
        FRAME.fan,
        FRAME.turretSelf,
        FRAME.barrel,
      ],
    );
    swapInPlace(this.background, background);
    swapInPlace(this.warning, warning);
  }
}
