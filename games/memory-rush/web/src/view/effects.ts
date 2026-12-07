// 本地純表現（火花、碎屑、浮動數字、震動）：固定步長 1/60 s 累加器更新，渲染時以 alpha 內插（frontend §5）。
// 全部走物件池；熱路徑不配置。
import { BitmapText, Container, Sprite } from 'pixi.js';
import type { Texture } from 'pixi.js';
import { C } from './palette';
import { Pool } from './pool';

const STEP_MS = 1000 / 60;

interface Particle {
  sprite: Sprite;
  x: number;
  y: number;
  px: number;
  py: number;
  vx: number;
  vy: number;
  spin: number;
  age: number;
  life: number;
  /** 0 = 一般；1 = 淡出且放大的圓環 */
  mode: number;
}

interface Floater {
  text: BitmapText;
  x: number;
  y: number;
  py: number;
  age: number;
  life: number;
}

export class Effects {
  readonly layer = new Container();
  readonly textLayer = new Container();
  private readonly particles: Particle[] = [];
  private readonly floaters: Floater[] = [];
  private readonly particlePool: Pool<Particle>;
  private readonly floaterPool: Pool<Floater>;
  private acc = 0;
  /** 畫面震動剩餘毫秒。 */
  shakeMs = 0;
  /** 全畫面閃光剩餘毫秒。 */
  flashMs = 0;
  /** Boss 警告剩餘毫秒。 */
  warningMs = 0;
  /** 世界旋轉 180°（座位 2、3）：浮動文字在不旋轉的覆蓋層，座標要自己翻。 */
  flip = false;

  constructor(
    private readonly textures: { spark: Texture; shard: Texture; ring: Texture },
    private readonly reducedMotion: boolean,
  ) {
    this.layer.blendMode = 'add';
    this.particlePool = new Pool<Particle>(
      () => {
        const sprite = new Sprite(textures.spark);
        sprite.anchor.set(0.5);
        this.layer.addChild(sprite);
        return {
          sprite,
          x: 0,
          y: 0,
          px: 0,
          py: 0,
          vx: 0,
          vy: 0,
          spin: 0,
          age: 0,
          life: 0,
          mode: 0,
        };
      },
      (p) => {
        p.sprite.visible = false;
        p.sprite.alpha = 1;
        p.sprite.scale.set(1);
        p.sprite.tint = 0xffffff;
        p.sprite.rotation = 0;
      },
      64,
    );
    this.floaterPool = new Pool<Floater>(
      () => {
        const text = new BitmapText({
          text: '',
          style: { fontFamily: 'sans-serif', fontSize: 44, fontWeight: '700', fill: C.gold },
        });
        text.anchor.set(0.5);
        this.textLayer.addChild(text);
        return { text, x: 0, y: 0, py: 0, age: 0, life: 0 };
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
    tex: Texture,
    x: number,
    y: number,
    speed: number,
    angle: number,
    life: number,
    tint: number,
    mode: number,
  ): void {
    const p = this.particlePool.acquire();
    p.sprite.texture = tex;
    p.sprite.tint = tint;
    p.sprite.visible = true;
    p.x = p.px = x;
    p.y = p.py = y;
    p.vx = Math.cos(angle) * speed;
    p.vy = Math.sin(angle) * speed;
    p.spin = (Math.random() - 0.5) * 0.4;
    p.age = 0;
    p.life = life;
    p.mode = mode;
    this.particles.push(p);
  }

  /** 命中未擊殺：閃白一下 + 銅色火花 6 顆（120 ms）。 */
  hit(x: number, y: number): void {
    this.emit(this.textures.ring, x, y, 0, 0, 120, 0xffffff, 1);
    for (let i = 0; i < 6; i++) {
      this.emit(
        this.textures.spark,
        x,
        y,
        4 + Math.random() * 3,
        Math.random() * Math.PI * 2,
        120,
        C.copper,
        0,
      );
    }
  }

  /** 擊殺：4–6 片碎屑 + 浮動數字（600 ms）。fake = 假貨（灰）。 */
  kill(x: number, y: number, amount: number, fake: boolean, jackpot: boolean): void {
    const n = 4 + Math.floor(Math.random() * 3);
    for (let i = 0; i < n; i++) {
      this.emit(
        this.textures.shard,
        x,
        y,
        3 + Math.random() * 4,
        Math.random() * Math.PI * 2,
        600,
        fake ? C.smoke : C.gold,
        0,
      );
    }
    this.emit(this.textures.ring, x, y, 0, 0, 300, fake ? C.smoke : C.gold, 1);
    this.floatText(
      x,
      y,
      fake ? '假貨 +0' : `+${String(amount)}`,
      fake ? C.smoke : C.gold,
      fake ? 800 : 600,
    );
    if (jackpot && !this.reducedMotion) {
      this.shakeMs = 500;
      this.flashMs = 500;
    }
  }

  /** 翻新貨揭曉真品。 */
  genuine(x: number, y: number): void {
    this.floatText(x, y - 40, '真品！', C.gold, 800);
  }

  /** 被拒：砲口一縷灰煙（200 ms）。 */
  fizzle(x: number, y: number): void {
    for (let i = 0; i < 5; i++) {
      this.emit(
        this.textures.spark,
        x,
        y,
        1 + Math.random(),
        -Math.PI / 2 + (Math.random() - 0.5),
        200,
        C.smoke,
        0,
      );
    }
  }

  bossWarning(): void {
    this.warningMs = 1500;
  }

  private floatText(x: number, y: number, s: string, tint: number, life: number): void {
    const f = this.floaterPool.acquire();
    f.text.text = s;
    f.text.tint = tint === C.gold ? 0xffffff : tint;
    f.text.visible = true;
    f.x = this.flip ? 1600 - x : x;
    f.y = f.py = this.flip ? 900 - y : y;
    f.age = 0;
    f.life = life;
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
      const k = p.age / p.life;
      s.alpha = 1 - k;
      if (p.mode === 1) s.scale.set(0.5 + k * 1.5);
      else s.rotation += p.spin * alpha;
    }
    for (const f of this.floaters) {
      f.text.x = f.x;
      f.text.y = f.py + (f.y - f.py) * alpha;
      const k = f.age / f.life;
      f.text.alpha = k < 0.7 ? 1 : 1 - (k - 0.7) / 0.3;
      f.text.scale.set(k < 0.15 ? 0.6 + (k / 0.15) * 0.6 : 1.2 - Math.min(k, 0.5) * 0.4);
    }
    this.shakeMs = Math.max(0, this.shakeMs - dtMs);
    this.flashMs = Math.max(0, this.flashMs - dtMs);
    this.warningMs = Math.max(0, this.warningMs - dtMs);
  }

  private step(): void {
    let w = 0;
    const ps = this.particles;
    for (const p of ps) {
      p.age += STEP_MS;
      if (p.age >= p.life) {
        this.particlePool.release(p);
        continue;
      }
      p.px = p.x;
      p.py = p.y;
      p.x += p.vx;
      p.y += p.vy;
      p.vx *= 0.92;
      p.vy *= 0.92;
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
      f.py = f.y;
      f.y -= 0.8;
      fs[w++] = f;
    }
    fs.length = w;
  }

  /** 分頁從背景回來：不補播，全部清掉。 */
  clear(): void {
    for (const p of this.particles) this.particlePool.release(p);
    for (const f of this.floaters) this.floaterPool.release(f);
    this.particles.length = 0;
    this.floaters.length = 0;
    this.shakeMs = 0;
    this.flashMs = 0;
    this.warningMs = 0;
  }
}
