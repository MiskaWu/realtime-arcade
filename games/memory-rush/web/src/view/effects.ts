// 本地純表現的打擊回饋（art-direction §6）：火花、碎屑、金幣、浮動數字、全畫面閃光與震動。
// 固定步長 1/60 s 累加器更新，渲染時以 alpha 內插（frontend §5）。全部走物件池；熱路徑不配置。
// 兩個圖層：碎屑與金幣是實物，用一般混色；火花、命中圈、灰煙是光，用加法混色（frontend §7「加法混色特效集中在獨立的特效層」）。
// 時間曲線在 feel.ts（有單元測試）。
import { BitmapText, Container, Sprite } from 'pixi.js';
import type { Texture } from 'pixi.js';
import { ScreenFlash, floatAlpha, popRise, popScale } from './feel';
import { C } from './palette';
import { Pool } from './pool';

const STEP_MS = 1000 / 60;

const Mode = {
  /** 命中火花：A08 四格依壽命播放，往外噴、減速。 */
  Spark: 0,
  /** 命中／擊殺的圓環：原地放大淡出。 */
  Ring: 1,
  /** 擊殺碎屑：先往外炸開，再飛向擊殺者的砲台。 */
  Shard: 2,
  /** 大獎金幣：往上噴、受重力落下，邊轉邊淡出。 */
  Coin: 3,
  /** 被拒的灰煙：往上飄、放大淡出。 */
  Puff: 4,
} as const;
type Mode = (typeof Mode)[keyof typeof Mode];

/** 碎屑炸開階段占壽命的比例；之後飛向擊殺者。 */
const SHARD_BURST = 0.3;
/** 派彩數字在擊殺點上方多少 px。 */
const KILL_TEXT_DY = 26;
/** 「真品！」再往上多少 px。 */
const GENUINE_TEXT_DY = 82;
const COIN_GRAVITY = 0.35;

interface Particle {
  sprite: Sprite;
  /** 從哪個池借出（決定在哪一層、歸還到哪裡）；同一種粒子可能在不同層，例如擊殺圓環。 */
  home: Pool<Particle> | null;
  frames: readonly Texture[] | null;
  x: number;
  y: number;
  px: number;
  py: number;
  vx: number;
  vy: number;
  spin: number;
  rot: number;
  prot: number;
  age: number;
  life: number;
  mode: Mode;
  /** 碎屑的終點（擊殺者的砲台）；沒有終點時為 NaN。 */
  tx: number;
  ty: number;
  scale: number;
}

interface Floater {
  text: BitmapText;
  x: number;
  y: number;
  age: number;
  life: number;
  /** 最終大小（大獎的數字比較大）。 */
  size: number;
}

export interface EffectTextures {
  readonly sparks: readonly Texture[];
  readonly shards: readonly Texture[];
  readonly coins: readonly Texture[];
  readonly ring: Texture;
  readonly puff: Texture;
}

export class Effects {
  /** 實物（碎屑、金幣），一般混色。 */
  readonly solidLayer = new Container();
  /** 光（火花、圓環、灰煙），加法混色。 */
  readonly glowLayer = new Container();
  readonly textLayer = new Container();
  private readonly particles: Particle[] = [];
  private readonly floaters: Floater[] = [];
  private readonly solidPool: Pool<Particle>;
  private readonly glowPool: Pool<Particle>;
  private readonly floaterPool: Pool<Floater>;
  private acc = 0;
  /** 大獎的全畫面閃光與震動（自己管間隔，§8）。 */
  readonly screen = new ScreenFlash();
  /** Boss 警告剩餘毫秒。 */
  warningMs = 0;
  /** 世界旋轉 180°（座位 2、3）：浮動文字在不旋轉的覆蓋層，座標要自己翻。 */
  flip = false;

  constructor(
    private readonly tex: EffectTextures,
    private readonly reducedMotion: boolean,
  ) {
    this.glowLayer.blendMode = 'add';
    const makePool = (layer: Container, prealloc: number): Pool<Particle> =>
      new Pool<Particle>(
        () => {
          const sprite = new Sprite(tex.ring);
          sprite.anchor.set(0.5);
          layer.addChild(sprite);
          return {
            sprite,
            home: null,
            frames: null,
            x: 0,
            y: 0,
            px: 0,
            py: 0,
            vx: 0,
            vy: 0,
            spin: 0,
            rot: 0,
            prot: 0,
            age: 0,
            life: 0,
            mode: Mode.Spark,
            tx: Number.NaN,
            ty: Number.NaN,
            scale: 1,
          };
        },
        (p) => {
          p.sprite.visible = false;
          p.sprite.alpha = 1;
          p.sprite.scale.set(1);
          p.sprite.tint = 0xffffff;
          p.sprite.rotation = 0;
          p.frames = null;
        },
        prealloc,
      );
    this.solidPool = makePool(this.solidLayer, 64);
    this.glowPool = makePool(this.glowLayer, 64);
    this.floaterPool = new Pool<Floater>(
      () => {
        const text = new BitmapText({
          text: '',
          style: {
            fontFamily: 'sans-serif',
            fontSize: 44,
            fontWeight: '800',
            // 字是白的，顏色由 tint 決定：派彩金色、假貨灰色（描邊一起變暗，仍是深色）
            fill: 0xffffff,
            stroke: { color: C.solderDark, width: 7, join: 'round' },
          },
        });
        text.anchor.set(0.5);
        this.textLayer.addChild(text);
        return { text, x: 0, y: 0, age: 0, life: 0, size: 1 };
      },
      (f) => {
        f.text.visible = false;
        f.text.alpha = 1;
        f.text.scale.set(1);
        f.text.tint = 0xffffff;
      },
      48,
    );
  }

  private emit(
    pool: Pool<Particle>,
    tex: Texture,
    frames: readonly Texture[] | null,
    mode: Mode,
    x: number,
    y: number,
    speed: number,
    angle: number,
    life: number,
    tint: number,
  ): Particle {
    const p = pool.acquire();
    p.home = pool;
    p.sprite.texture = tex;
    p.sprite.tint = tint;
    p.sprite.visible = true;
    p.frames = frames;
    p.mode = mode;
    p.x = p.px = x;
    p.y = p.py = y;
    p.vx = Math.cos(angle) * speed;
    p.vy = Math.sin(angle) * speed;
    p.rot = p.prot = Math.random() * Math.PI * 2;
    p.spin = (Math.random() - 0.5) * 0.5;
    p.age = 0;
    p.life = life;
    p.tx = Number.NaN;
    p.ty = Number.NaN;
    p.scale = 1;
    this.particles.push(p);
    return p;
  }

  private ring(
    pool: Pool<Particle>,
    x: number,
    y: number,
    life: number,
    tint: number,
    scale: number,
  ): void {
    const p = this.emit(pool, this.tex.ring, null, Mode.Ring, x, y, 0, 0, life, tint);
    p.scale = scale;
    p.rot = p.prot = 0;
  }

  /** 命中未擊殺：命中圈 + 銅色火花 6 顆（120 ms，§6）。目標本身的閃白與縮放由場景處理。 */
  hit(x: number, y: number): void {
    this.ring(this.glowPool, x, y, 120, 0xffffff, 0.6);
    const first = this.tex.sparks[0];
    if (first === undefined) return;
    for (let i = 0; i < 6; i++) {
      const a = (i / 6) * Math.PI * 2 + Math.random() * 0.8;
      const p = this.emit(
        this.glowPool,
        first,
        this.tex.sparks,
        Mode.Spark,
        x,
        y,
        4 + Math.random() * 3,
        a,
        120 + Math.random() * 60,
        0xffffff,
      );
      p.scale = 1.4 + Math.random() * 0.6;
    }
  }

  /**
   * 擊殺：碎成 4–6 片晶片碎屑飛向擊殺者的砲台 (tx, ty)；金色數字 +派彩 彈出上飄（600 ms，§6）。
   * seatTint 是擊殺者的座位色：擊殺圓環用它，四人場看得出是誰打下的。
   * fake = 翻新貨假貨：碎成灰、原地散落、數字 +0。jackpot = 倍率 ≥ 30：再加全畫面閃光、震動與金幣。
   */
  kill(
    x: number,
    y: number,
    tx: number,
    ty: number,
    seatTint: number,
    amount: number,
    fake: boolean,
    jackpot: boolean,
  ): void {
    const n = 4 + Math.floor(Math.random() * 3);
    for (let i = 0; i < n; i++) {
      const tex = this.tex.shards[(i + Math.floor(Math.random() * 6)) % this.tex.shards.length];
      if (tex === undefined) continue;
      const a = (i / n) * Math.PI * 2 + Math.random() * 0.6;
      const p = this.emit(
        this.solidPool,
        tex,
        null,
        Mode.Shard,
        x,
        y,
        5 + Math.random() * 4,
        a,
        fake ? 800 : 600,
        fake ? C.smoke : 0xffffff,
      );
      p.scale = 1.6 + Math.random() * 0.5;
      if (!fake) {
        p.tx = tx;
        p.ty = ty;
      }
    }
    // 圓環是一般混色：加法混色的座位色疊在藍綠底上會偏綠，和跌價綠、4P 綠分不開
    if (fake) this.ring(this.glowPool, x, y, 300, C.smoke, 1);
    else this.ring(this.solidPool, x, y, 300, seatTint, 1);
    // 數字浮在擊殺點上方一點，碎屑炸開的那一刻不被字蓋住
    this.floatText(
      x,
      y - KILL_TEXT_DY,
      fake ? '假貨 +0' : `+${String(amount)}`,
      fake ? C.smoke : C.gold,
      fake ? 800 : 600,
      jackpot ? 1.4 : 1,
    );
    if (jackpot) {
      this.coins(x, y);
      if (!this.reducedMotion) this.screen.trigger();
    }
  }

  private coins(x: number, y: number): void {
    const first = this.tex.coins[0];
    if (first === undefined) return;
    for (let i = 0; i < 14; i++) {
      // 往左上、右上兩側噴，不穿過擊殺點正上方的數字與「真品！」
      const a = -Math.PI / 2 + (i % 2 === 0 ? -1 : 1) * (0.85 + Math.random() * 0.5);
      const p = this.emit(
        this.solidPool,
        first,
        this.tex.coins,
        Mode.Coin,
        x,
        y,
        7 + Math.random() * 6,
        a,
        900 + Math.random() * 300,
        0xffffff,
      );
      p.scale = 1.1 + Math.random() * 0.4;
      p.rot = p.prot = 0;
      // 每枚金幣的翻轉起點錯開，不會整群同步
      p.spin = Math.floor(Math.random() * 6);
    }
  }

  /** 翻新貨揭曉真品。 */
  genuine(x: number, y: number): void {
    // 派彩數字彈到 1.4 × 1.35 倍時約 85 px 高：「真品！」放在它上方，不疊字
    this.floatText(x, y - KILL_TEXT_DY - GENUINE_TEXT_DY, '真品！', C.gold, 800, 0.8);
  }

  /** 被拒：砲口一縷灰煙（200 ms）。 */
  fizzle(x: number, y: number): void {
    for (let i = 0; i < 4; i++) {
      const p = this.emit(
        this.glowPool,
        this.tex.puff,
        null,
        Mode.Puff,
        x,
        y,
        0.8 + Math.random() * 0.6,
        -Math.PI / 2 + (Math.random() - 0.5),
        200,
        C.smoke,
      );
      p.scale = 0.6;
    }
  }

  bossWarning(): void {
    this.warningMs = 1500;
  }

  private floatText(
    x: number,
    y: number,
    s: string,
    tint: number,
    life: number,
    size: number,
  ): void {
    const f = this.floaterPool.acquire();
    f.text.text = s;
    f.text.tint = tint;
    f.text.visible = true;
    f.x = this.flip ? 1600 - x : x;
    f.y = this.flip ? 900 - y : y;
    f.age = 0;
    f.life = life;
    f.size = size;
    this.floaters.push(f);
  }

  /** 固定步長更新，然後以 alpha 內插寫入顯示物件。 */
  update(dtMs: number): void {
    this.acc += Math.min(dtMs, 100);
    while (this.acc >= STEP_MS) {
      this.acc -= STEP_MS;
      this.step();
    }
    const alpha = this.acc / STEP_MS;
    for (const p of this.particles) {
      const s = p.sprite;
      s.x = p.px + (p.x - p.px) * alpha;
      s.y = p.py + (p.y - p.py) * alpha;
      const k = Math.min(1, p.age / p.life);
      switch (p.mode) {
        case Mode.Ring:
          s.alpha = 1 - k;
          s.scale.set(p.scale * (0.5 + k * 1.5));
          break;
        case Mode.Spark: {
          const fr = p.frames;
          if (fr !== null) {
            const t = fr[Math.min(fr.length - 1, Math.floor(k * fr.length))];
            if (t !== undefined) s.texture = t;
          }
          s.alpha = 1;
          s.scale.set(p.scale);
          break;
        }
        case Mode.Shard: {
          s.rotation = p.prot + (p.rot - p.prot) * alpha;
          // 飛到終點前縮小、最後一段淡出：看起來是被「收進」擊殺者那裡
          const end = Math.max(0, (k - 0.8) / 0.2);
          s.scale.set(p.scale * (1 - 0.6 * end));
          s.alpha = Number.isNaN(p.tx) ? 1 - k : 1 - end;
          break;
        }
        case Mode.Coin: {
          const fr = p.frames;
          if (fr !== null) {
            const t = fr[(Math.floor(p.age / 60) + p.spin) % fr.length];
            if (t !== undefined) s.texture = t;
          }
          s.scale.set(p.scale);
          s.alpha = k < 0.75 ? 1 : 1 - (k - 0.75) / 0.25;
          break;
        }
        case Mode.Puff:
          s.alpha = 0.7 * (1 - k);
          s.scale.set(p.scale * (1 + k * 1.5));
          break;
      }
    }
    for (const f of this.floaters) {
      const ms = f.age + alpha * STEP_MS;
      f.text.x = f.x;
      f.text.y = f.y + popRise(ms);
      f.text.alpha = floatAlpha(f.age / f.life);
      f.text.scale.set(popScale(ms) * f.size);
    }
    this.screen.advance(Math.min(dtMs, 100));
    this.warningMs = Math.max(0, this.warningMs - dtMs);
  }

  private step(): void {
    let w = 0;
    const ps = this.particles;
    for (const p of ps) {
      p.age += STEP_MS;
      if (p.age >= p.life) {
        p.home?.release(p);
        continue;
      }
      p.px = p.x;
      p.py = p.y;
      p.prot = p.rot;
      switch (p.mode) {
        case Mode.Shard: {
          const k = p.age / p.life;
          if (k > SHARD_BURST && !Number.isNaN(p.tx)) {
            // 飛向擊殺者：拉力越來越強
            const q = (k - SHARD_BURST) / (1 - SHARD_BURST);
            const pull = 0.05 + 0.3 * q * q;
            p.x += (p.tx - p.x) * pull;
            p.y += (p.ty - p.y) * pull;
            p.vx *= 0.7;
            p.vy *= 0.7;
          }
          p.x += p.vx;
          p.y += p.vy;
          p.vx *= 0.88;
          p.vy *= 0.88;
          p.rot += p.spin;
          break;
        }
        case Mode.Coin:
          p.x += p.vx;
          p.y += p.vy;
          p.vx *= 0.98;
          p.vy += COIN_GRAVITY;
          break;
        case Mode.Spark:
        case Mode.Ring:
        case Mode.Puff:
          p.x += p.vx;
          p.y += p.vy;
          p.vx *= 0.9;
          p.vy *= 0.9;
          break;
      }
      ps[w++] = p;
    }
    ps.length = w;
    w = 0;
    const fs = this.floaters;
    for (const f of fs) {
      f.age += STEP_MS;
      if (f.age >= f.life) {
        this.floaterPool.release(f);
        continue;
      }
      fs[w++] = f;
    }
    fs.length = w;
  }

  /** 分頁從背景回來、新的一局：不補播，全部清掉。 */
  clear(): void {
    for (const p of this.particles) p.home?.release(p);
    for (const f of this.floaters) this.floaterPool.release(f);
    this.particles.length = 0;
    this.floaters.length = 0;
    this.screen.reset();
    this.warningMs = 0;
  }
}
