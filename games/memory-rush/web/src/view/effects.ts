// 本地純表現的打擊回饋（art-direction §6、§6.1）：火花、圓環、碎屑、金幣、浮動數字與座位提示。
// 粒子與文字以固定步長 1/60 s 累加器更新，渲染時以 alpha 內插（frontend §5）；金幣的位置只看渲染時間軸上的 tick，
// 和名牌加分同一條時間線（show.ts）。全部走物件池；熱路徑不配置。
// 兩個圖層：碎屑、金幣與拖尾是實物，用一般混色；火花、命中圈、灰煙是光，用加法混色（frontend §7）。
// 要演什麼由 show.ts 的計畫決定（誰打的、哪一級、真假、減少動態），這裡只照著畫。
import { BitmapText, Container, Sprite } from 'pixi.js';
import type { Texture } from 'pixi.js';
import type { KillTier } from '../state/celebrate';
import { BADGE_MS, badgeAlpha, floatAlpha, popRise, popScale } from './feel';
import { C } from './palette';
import { Pool } from './pool';
import { CoinPath, coinPos } from './show';
import type { KillShow } from './show';

const STEP_MS = 1000 / 60;

const Mode = {
  /** 命中火花：A08 四格依壽命播放，往外噴、減速。 */
  Spark: 0,
  /** 命中／擊殺的圓環：原地放大淡出。 */
  Ring: 1,
  /** 擊殺碎屑：先往外炸開，再飛向擊殺者的砲台。 */
  Shard: 2,
  /** 被拒的灰煙：往上飄、放大淡出。 */
  Puff: 3,
} as const;
type Mode = (typeof Mode)[keyof typeof Mode];

/** 碎屑炸開階段占壽命的比例；之後飛向擊殺者。 */
const SHARD_BURST = 0.3;
/** 派彩數字在擊殺點上方多少 px、停留多久（金幣飛到名牌前都還看得到）。 */
const KILL_TEXT_DY = 26;
const KILL_TEXT_MS = 800;
/** 同一座位的大獎提示往場內疊，一行多高。 */
const BADGE_ROW = 40;
/** 派彩數字放大到 1.4 倍、彈到最大時約 85 px 高：上面一行字放在這麼高的地方，不疊字。 */
const LINE_DY = 82;
/** 金幣拖尾：幾個殘影、每個往回看幾 tick。 */
const TRAIL = 3;
const TRAIL_STEP_TICKS = 0.5;
/** 別人的金幣比自己的小一點。 */
const OTHER_COIN_SCALE = 0.8;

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
  /** 最亮時的不透明度（別人的演出淡一點）。 */
  peak: number;
}

interface Floater {
  text: BitmapText;
  x: number;
  y: number;
  age: number;
  life: number;
  /** 最終大小（大獎的數字比較大、別人的比較小）。 */
  size: number;
  peak: number;
  /** 從小彈到大再上飄；false 時只淡入淡出（減少動態、座位提示）。 */
  pop: boolean;
  /** 座位提示：照 badgeAlpha 淡入淡出、不上飄。 */
  badge: boolean;
  /** 座位提示是哪個座位的（同一座位的提示往下疊，不重疊）；不是提示時 −1。 */
  seat: number;
}

interface Coin {
  readonly path: CoinPath;
  readonly sprite: Sprite;
  readonly trail: readonly Sprite[];
  peak: number;
  scale: number;
  /** 翻轉動畫的起點，每枚錯開。 */
  phase: number;
}

export interface EffectTextures {
  readonly sparks: readonly Texture[];
  readonly shards: readonly Texture[];
  readonly coins: readonly Texture[];
  readonly ring: Texture;
  readonly puff: Texture;
}

/** 一次擊殺要畫的東西：位置都是世界座標（場地 px）。 */
export interface KillArgs {
  x: number;
  y: number;
  /** 碎屑飛去的地方（擊殺者的砲台）。 */
  turretX: number;
  turretY: number;
  /** 金幣飛去的地方（擊殺者的名牌）。 */
  plateX: number;
  plateY: number;
  /** 擊殺者的座位色。 */
  tint: number;
  amount: number;
  multiplier: number;
  /** 擊殺特效在渲染時間軸上的 tick（金幣從這裡起算）。 */
  t0: number;
  tier: KillTier;
  show: KillShow;
  /** 翻新貨揭曉真品：多一行「真品！」。 */
  genuine: boolean;
}

export interface EffectStats {
  particles: number;
  coins: number;
  floaters: number;
  badges: number;
}

export class Effects {
  /** 實物（碎屑、金幣與拖尾），一般混色。 */
  readonly solidLayer = new Container();
  /** 光（火花、圓環、灰煙），加法混色。 */
  readonly glowLayer = new Container();
  readonly textLayer = new Container();
  private readonly particles: Particle[] = [];
  private readonly floaters: Floater[] = [];
  private readonly coins: Coin[] = [];
  private readonly solidPool: Pool<Particle>;
  private readonly glowPool: Pool<Particle>;
  private readonly floaterPool: Pool<Floater>;
  private readonly coinPool: Pool<Coin>;
  private readonly pos = { x: 0, y: 0 };
  private acc = 0;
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
            peak: 1,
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
    this.solidPool = makePool(this.solidLayer, 96);
    this.glowPool = makePool(this.glowLayer, 96);
    this.floaterPool = new Pool<Floater>(
      () => {
        const text = new BitmapText({
          text: '',
          style: {
            fontFamily: 'sans-serif',
            fontSize: 44,
            fontWeight: '800',
            // 字是白的，顏色由 tint 決定：派彩金色、假貨灰色、座位提示用座位色（描邊一起變暗，仍是深色）
            fill: 0xffffff,
            stroke: { color: C.solderDark, width: 7, join: 'round' },
          },
        });
        text.anchor.set(0.5);
        this.textLayer.addChild(text);
        return {
          text,
          x: 0,
          y: 0,
          age: 0,
          life: 0,
          size: 1,
          peak: 1,
          pop: true,
          badge: false,
          seat: -1,
        };
      },
      (f) => {
        f.text.visible = false;
        f.text.alpha = 1;
        f.text.scale.set(1);
        f.text.tint = 0xffffff;
      },
      48,
    );
    const firstCoin = tex.coins[0];
    this.coinPool = new Pool<Coin>(
      () => {
        // 拖尾是半透明的金幣殘影，一般混色、畫在金幣後面：加法混色疊在藍綠底上會變成綠色的泡泡
        const trail: Sprite[] = [];
        for (let k = 0; k < TRAIL; k++) {
          const t = new Sprite(firstCoin);
          t.anchor.set(0.5);
          this.solidLayer.addChild(t);
          trail.push(t);
        }
        const sprite = new Sprite(firstCoin);
        sprite.anchor.set(0.5);
        this.solidLayer.addChild(sprite);
        return { path: new CoinPath(), sprite, trail, peak: 1, scale: 1, phase: 0 };
      },
      (c) => {
        c.sprite.visible = false;
        for (const t of c.trail) t.visible = false;
      },
      64,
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
    peak: number,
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
    p.peak = peak;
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
    peak: number,
  ): void {
    const p = this.emit(pool, this.tex.ring, null, Mode.Ring, x, y, 0, 0, life, tint, peak);
    p.scale = scale;
    p.rot = p.prot = 0;
  }

  /**
   * 命中未擊殺：命中圈 + 銅色火花 6 顆（120 ms，§6）；peak 是別人打的時候淡一點。
   * 目標本身的閃白與縮放由場景處理。減少動態時不噴粒子（§8）。
   */
  hit(x: number, y: number, peak: number): void {
    if (this.reducedMotion) return;
    this.ring(this.glowPool, x, y, 120, 0xffffff, 0.6, peak);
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
        peak,
      );
      p.scale = 1.4 + Math.random() * 0.6;
    }
  }

  /** 碎成 4–6 片晶片碎屑：有終點時炸開後飛向終點（擊殺者的砲台），沒有時原地散落。 */
  private shards(
    x: number,
    y: number,
    tx: number,
    ty: number,
    tint: number,
    life: number,
    peak: number,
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
        life,
        tint,
        peak,
      );
      p.scale = 1.6 + Math.random() * 0.5;
      p.tx = tx;
      p.ty = ty;
    }
  }

  /**
   * 擊殺（§6、§6.1）：照計畫畫碎屑、分級的圓環、金幣（飛向擊殺者的名牌，和名牌加分同一條時間線）、
   * 派彩數字與倍率字。自己打下 Boss 的壓暗與中央大字、別人大獎的座位提示由場景處理。
   */
  kill(k: KillArgs): void {
    const s = k.show;
    if (s.particles) {
      this.shards(k.x, k.y, k.turretX, k.turretY, 0xffffff, 600, s.alpha);
      // 圓環是一般混色：加法混色的座位色疊在藍綠底上會偏綠，和跌價綠、4P 綠分不開
      if (s.rings >= 1) this.ring(this.solidPool, k.x, k.y, 300, k.tint, 1, s.alpha);
      if (s.rings >= 2) this.ring(this.glowPool, k.x, k.y, 280, 0xffffff, 0.7, s.alpha * 0.7);
      if (s.rings >= 3) this.ring(this.solidPool, k.x, k.y, 450, k.tint, 1.7, s.alpha);
      if (s.gold)
        this.ring(this.solidPool, k.x, k.y, 550, C.gold, k.tier.fountain ? 3 : 2.3, s.alpha);
    }
    for (let i = 0; i < s.coins; i++) this.coin(k, i);
    // 滿版的中央大字已經寫了派彩，擊殺點不再寫一次
    if (s.fullscreen) return;
    const big = k.tier.gold ? 1.4 : 1;
    this.floatText(
      k.x,
      k.y - KILL_TEXT_DY,
      `+${String(k.amount)}`,
      C.gold,
      KILL_TEXT_MS,
      big * s.textScale,
      s.alpha,
      s.pop,
    );
    let line = 1;
    if (s.multText) {
      this.floatText(
        k.x,
        k.y - KILL_TEXT_DY - LINE_DY * s.textScale,
        `×${String(k.multiplier)}`,
        C.gold,
        800,
        1.2 * s.textScale,
        s.alpha,
        s.pop,
      );
      line++;
    }
    if (k.genuine) {
      this.floatText(
        k.x,
        k.y - KILL_TEXT_DY - LINE_DY * line * s.textScale,
        '真品！',
        C.gold,
        800,
        0.8 * s.textScale,
        s.alpha,
        s.pop,
      );
    }
  }

  private coin(k: KillArgs, i: number): void {
    const c = this.coinPool.acquire();
    c.path.reset(k.t0, k.tier, i, k.show.coins, k.x, k.y, k.plateX, k.plateY);
    c.peak = k.show.alpha;
    c.scale = (1.1 + ((i * 7) % 5) * 0.08) * (k.show.alpha < 1 ? OTHER_COIN_SCALE : 1);
    c.phase = i % 6;
    this.coins.push(c);
  }

  /** 翻新貨揭曉假貨：不慶祝（§6）——碎成灰、原地散落、灰色圓環、灰色字「假貨 +0」，不噴金幣。 */
  fake(x: number, y: number, peak: number): void {
    if (!this.reducedMotion) {
      this.shards(x, y, Number.NaN, Number.NaN, C.smoke, 800, peak);
      this.ring(this.glowPool, x, y, 300, C.smoke, 1, peak);
    }
    this.floatText(x, y - KILL_TEXT_DY, '假貨 +0', C.smoke, 800, 1, peak, !this.reducedMotion);
  }

  /** 被拒：砲口一縷灰煙（200 ms）。減少動態時不噴。 */
  fizzle(x: number, y: number): void {
    if (this.reducedMotion) return;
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
        1,
      );
      p.scale = 0.6;
    }
  }

  /**
   * 別人的大獎：他的名牌旁一行小提示（覆蓋層座標，不旋轉），只淡入淡出（§6）。
   * 同一座位已有提示時往場內疊一行（dir 是往場內的方向，+1 往下、−1 往上）。
   */
  seatBadge(x: number, y: number, dir: 1 | -1, s: string, tint: number, seat: number): void {
    let row = 0;
    for (const o of this.floaters) if (o.badge && o.seat === seat) row++;
    const f = this.floaterPool.acquire();
    f.text.text = s;
    f.text.tint = tint;
    f.text.visible = true;
    f.x = x;
    f.y = y + row * BADGE_ROW * dir;
    f.age = 0;
    f.life = BADGE_MS;
    f.size = 0.6;
    f.peak = 1;
    f.pop = false;
    f.badge = true;
    f.seat = seat;
    this.floaters.push(f);
  }

  private floatText(
    x: number,
    y: number,
    s: string,
    tint: number,
    life: number,
    size: number,
    peak: number,
    pop: boolean,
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
    f.peak = peak;
    f.pop = pop;
    f.badge = false;
    f.seat = -1;
    this.floaters.push(f);
  }

  /** 固定步長更新粒子與文字，然後以 alpha 內插寫入顯示物件；金幣直接照畫面時刻 rt 擺。 */
  update(dtMs: number, rt: number): void {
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
          s.alpha = p.peak * (1 - k);
          s.scale.set(p.scale * (0.5 + k * 1.5));
          break;
        case Mode.Spark: {
          const fr = p.frames;
          if (fr !== null) {
            const t = fr[Math.min(fr.length - 1, Math.floor(k * fr.length))];
            if (t !== undefined) s.texture = t;
          }
          s.alpha = p.peak;
          s.scale.set(p.scale);
          break;
        }
        case Mode.Shard: {
          s.rotation = p.prot + (p.rot - p.prot) * alpha;
          // 飛到終點前縮小、最後一段淡出：看起來是被「收進」擊殺者那裡
          const end = Math.max(0, (k - 0.8) / 0.2);
          s.scale.set(p.scale * (1 - 0.6 * end));
          s.alpha = p.peak * (Number.isNaN(p.tx) ? 1 - k : 1 - end);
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
      if (f.badge) {
        f.text.y = f.y;
        f.text.alpha = badgeAlpha(ms);
        f.text.scale.set(f.size);
        continue;
      }
      f.text.y = f.y + (f.pop ? popRise(ms) : 0);
      f.text.alpha = f.peak * floatAlpha(f.age / f.life);
      f.text.scale.set((f.pop ? popScale(ms) : 1) * f.size);
    }
    this.placeCoins(rt);
  }

  /** 金幣與拖尾照畫面時刻 rt 擺；到達名牌的那一刻消失（名牌同時加上這一份）。 */
  private placeCoins(rt: number): void {
    const frames = this.tex.coins;
    const pos = this.pos;
    let w = 0;
    const cs = this.coins;
    for (const c of cs) {
      if (rt >= c.path.arrive) {
        this.coinPool.release(c);
        continue;
      }
      cs[w++] = c;
      const s = c.sprite;
      if (!coinPos(c.path, rt, pos)) {
        s.visible = false;
        for (const t of c.trail) t.visible = false;
        continue;
      }
      const tex = frames[Math.floor((rt - c.path.t0) * 0.8 + c.phase) % frames.length];
      if (tex !== undefined) s.texture = tex;
      s.visible = true;
      s.position.set(pos.x, pos.y);
      s.scale.set(c.scale);
      s.alpha = c.peak;
      const flying = rt > c.path.go;
      for (let k = 0; k < c.trail.length; k++) {
        const t = c.trail[k];
        if (t === undefined) continue;
        if (!flying || !coinPos(c.path, rt - (k + 1) * TRAIL_STEP_TICKS, pos)) {
          t.visible = false;
          continue;
        }
        if (tex !== undefined) t.texture = tex;
        t.visible = true;
        t.position.set(pos.x, pos.y);
        t.scale.set(c.scale * (1 - (k + 1) * 0.15));
        t.alpha = 0.28 * (1 - (k + 1) * 0.25) * c.peak;
      }
    }
    cs.length = w;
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

  /** 測試鉤子用：目前在畫面上的粒子、金幣、文字與座位提示各有幾個。 */
  stats(): EffectStats {
    let badges = 0;
    for (const f of this.floaters) if (f.badge) badges++;
    return {
      particles: this.particles.length,
      coins: this.coins.length,
      floaters: this.floaters.length - badges,
      badges,
    };
  }

  /** 分頁從背景回來、重連、新的一局：不補播，全部清掉（含還在飛的金幣與座位提示）。 */
  clear(): void {
    for (const p of this.particles) p.home?.release(p);
    for (const f of this.floaters) this.floaterPool.release(f);
    for (const c of this.coins) this.coinPool.release(c);
    this.particles.length = 0;
    this.floaters.length = 0;
    this.coins.length = 0;
  }
}
