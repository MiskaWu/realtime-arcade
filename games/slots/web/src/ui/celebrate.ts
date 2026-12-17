// 慶祝的畫面層（game-rules §12.3）：照 ui/fxPlan.ts 的計畫演，蓋在轉輪區上。慶祝只在這一局呈現完之後開始，
// 不擋下一局：按旋轉時主畫面先收掉它。中獎級只有贏分欄跑分；大獎以上另有看板、晶屑、略過鍵，主題角色照款式的設定。
import type { Round, TitleView } from '../shared/domain';
import { HOLD_MS, TIER_LABEL, fxPlan, skipStep, tierAt, timesText, valueAt } from './fxPlan';
import type { Cutin, FxPlan } from './fxPlan';

/** 主題角色的切入圖：每款一個資料夾，沒有角色的款式沒有這個檔（art/tools/slots.py build）。 */
const CUTINS: Readonly<Record<string, string>> = import.meta.glob<string>(
  '../assets/*/fx-cutin.webp',
  {
    eager: true,
    import: 'default',
    query: '?url',
  },
);

/** 看板淡入、自己收掉時淡出。透明度的變化不算動態，減少動態時照樣淡入淡出。 */
const FADE_MS = 300;
/** 鎚落時轉輪區小震一下。 */
const SHAKE_MS = 350;
/** 角色切入的長度：進場 0.35、蓄力 0.4、揮下 0.25、停留 0.6、退場 0.45 秒（§16「約 2 秒」）；揮下結束的那一刻是鎚落。 */
const CUTIN_MS = 2050;
const EASE_OUT = 'cubic-bezier(0.2, 0.7, 0.3, 1)';
const EASE_IN = 'cubic-bezier(0.5, 0, 0.9, 0.6)';
const EASE_IN_OUT = 'ease-in-out';

const fmt = (n: number): string => n.toLocaleString('en-US');

function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  e.className = cls;
  return e;
}

export class Celebration {
  readonly el: HTMLElement;
  private readonly shards: Shards;
  private readonly board: HTMLElement;
  private readonly tier: HTMLElement;
  private readonly num: HTMLElement;
  private readonly times: HTMLElement;
  private readonly cutin: HTMLImageElement | null;
  private plan: FxPlan | null = null;
  private t0 = 0;
  private frame = 0;
  private fired = 0;
  private cutinStarted = false;
  private readonly running: Animation[] = [];

  constructor(
    private readonly t: TitleView,
    private readonly mach: HTMLElement,
    private readonly still: () => boolean,
    private readonly panel: (text: string) => void,
  ) {
    this.el = el('div', 'fx');
    this.el.hidden = true;
    this.shards = new Shards(this.el);
    this.board = el('div', 'fx-board');
    this.board.setAttribute('aria-hidden', 'true');
    this.tier = el('span', 'fx-tier');
    this.num = el('span', 'fx-num');
    this.num.dataset['testid'] = 'fx-win';
    this.times = el('span', 'fx-x');
    this.board.append(this.tier, this.num, this.times);
    const url = CUTINS[`../assets/${t.id}/fx-cutin.webp`];
    this.cutin = t.fx.cutin !== undefined && url !== undefined ? el('img', 'fx-cutin') : null;
    if (this.cutin !== null && url !== undefined) {
      this.cutin.src = url;
      this.cutin.alt = '';
      this.cutin.hidden = true;
      this.cutin.decoding = 'async';
    }
    const skip = el('button', 'fx-skip');
    skip.type = 'button';
    skip.textContent = '略過';
    skip.dataset['testid'] = 'fx-skip';
    skip.addEventListener('click', () => {
      this.skip();
    });
    this.el.append(
      el('div', 'fx-dim'),
      this.shards.canvas,
      ...(this.cutin === null ? [] : [this.cutin]),
      this.board,
      skip,
    );
  }

  /** 這一局呈現完：照計畫開始慶祝；不是中獎（0、回收、打平）什麼都不做。 */
  start(r: Round, takeover: boolean): void {
    this.close();
    const p = fxPlan(this.t, r.totalWin, r.totalBet, { still: this.still(), takeover });
    if (p === null) return;
    this.plan = p;
    this.t0 = performance.now();
    this.fired = 0;
    this.cutinStarted = false;
    if (p.board) {
      this.el.hidden = false;
      this.el.animate({ opacity: [0, 1] }, FADE_MS);
    }
    this.paint(0);
    this.frame = requestAnimationFrame(this.tick);
  }

  /** 「略過」：跑分中跳到最後（看板與贏分欄都是總贏分），跑完之後收掉。不改結果與積分。 */
  skip(): void {
    const p = this.plan;
    if (p === null) return;
    if (skipStep(p, performance.now() - this.t0) === 'close') {
      this.close();
      return;
    }
    this.t0 = performance.now() - p.countMs;
    this.fired = p.bursts.length;
    this.cutinStarted = true;
    this.stopMotion();
    this.paint(p.countMs);
  }

  /** 立刻收掉（按旋轉開始下一局、或第二下略過）。 */
  close(): void {
    cancelAnimationFrame(this.frame);
    this.plan = null;
    this.el.hidden = true;
    this.stopMotion();
  }

  private stopMotion(): void {
    for (const a of this.running.splice(0)) a.cancel();
    if (this.cutin !== null) this.cutin.hidden = true;
    this.shards.clear();
  }

  private readonly tick = (now: number): void => {
    const p = this.plan;
    if (p === null) return;
    const ms = now - this.t0;
    this.paint(ms);
    this.fire(p, ms);
    if (!p.board && ms >= p.countMs) {
      this.plan = null;
      return;
    }
    if (p.board && ms >= p.countMs + HOLD_MS) {
      this.fadeOut();
      return;
    }
    this.frame = requestAnimationFrame(this.tick);
  };

  private paint(ms: number): void {
    const p = this.plan;
    if (p === null) return;
    const v = valueAt(p, ms);
    if (p.panel) this.panel(fmt(v));
    if (!p.board) return;
    const tier = tierAt(p, ms);
    if (this.el.dataset['tier'] !== tier) this.el.dataset['tier'] = tier;
    setText(this.tier, TIER_LABEL[tier]);
    setText(this.num, fmt(v));
    setText(this.times, timesText(v, p.bet));
  }

  private fire(p: FxPlan, ms: number): void {
    for (let b = p.bursts[this.fired]; b !== undefined && ms >= b.at; b = p.bursts[this.fired]) {
      this.shards.burst(b.count);
      this.fired++;
    }
    if (p.cutin !== null && !this.cutinStarted && ms >= p.cutin.at) {
      this.cutinStarted = true;
      this.playCutin(p.cutin);
    }
  }

  /** 角色從左側淡入滑進、蓄力、揮下、停一下、淡出（§16）；減少動態時只淡入淡出。 */
  private playCutin(c: Cutin): void {
    const img = this.cutin;
    if (img === null) return;
    img.hidden = false;
    const done = (): void => {
      img.hidden = true;
    };
    if (!c.motion) {
      const a = img.animate({ opacity: [0, 1, 1, 0], offset: [0, 0.15, 0.8, 1] }, 2000);
      a.onfinish = done;
      this.running.push(a);
      return;
    }
    // 進場是淡入加短距離滑進、退場是淡出，不讓整張圖從畫面外掃過：細紋理高速掃過時，同一個像素一秒內會被亮的晶簇與暗的石頭
    // 輪流蓋過十幾次，照 WCAG 2.3.1 的算法就是閃光（2026-12-17 逐幀量過，原本的掃入是 14 次變化）。緩動寫在每一段，
    // 鎚落（第 4 個關鍵影格）才準確落在 c.impact。
    const a = img.animate(
      [
        { offset: 0, transform: 'translateX(-18%) rotate(0deg)', opacity: 0, easing: EASE_OUT },
        {
          offset: 350 / CUTIN_MS,
          transform: 'translateX(0) rotate(0deg)',
          opacity: 1,
          easing: EASE_IN_OUT,
        },
        {
          offset: 750 / CUTIN_MS,
          transform: 'translateX(-2%) rotate(-4deg)',
          opacity: 1,
          easing: EASE_IN,
        },
        {
          offset: 1000 / CUTIN_MS,
          transform: 'translateX(2%) rotate(3deg)',
          opacity: 1,
          easing: EASE_OUT,
        },
        {
          offset: 1600 / CUTIN_MS,
          transform: 'translateX(1%) rotate(1deg)',
          opacity: 1,
          easing: EASE_IN,
        },
        { offset: 1, transform: 'translateX(-8%) rotate(0deg)', opacity: 0 },
      ],
      { duration: CUTIN_MS },
    );
    a.onfinish = done;
    const shake = this.mach.animate(
      [
        { transform: 'translate(0, 0)' },
        { transform: 'translate(-3px, 2px)' },
        { transform: 'translate(2px, -1px)' },
        { transform: 'translate(0, 0)' },
      ],
      { duration: SHAKE_MS, delay: c.impact - c.at },
    );
    this.running.push(a, shake);
  }

  private fadeOut(): void {
    const a = this.el.animate({ opacity: [1, 0] }, FADE_MS);
    a.onfinish = () => {
      this.close();
    };
    this.running.push(a);
  }
}

function setText(e: HTMLElement, text: string): void {
  if (e.textContent !== text) e.textContent = text;
}

/** 晶屑：一層 canvas，從看板中央往外噴、受重力落下、淡出。顏色是這一款的外框、內框與中獎色。 */
class Shards {
  readonly canvas: HTMLCanvasElement;
  private parts: Part[] = [];
  private last = 0;
  private frame = 0;

  constructor(private readonly host: HTMLElement) {
    this.canvas = el('canvas', 'fx-shards');
    this.canvas.hidden = true;
  }

  burst(n: number): void {
    const ctx = this.fit();
    if (ctx === null) return;
    const css = getComputedStyle(this.host);
    const colors = ['--frame-outer', '--frame-inner', '--win'].map(
      (v) => css.getPropertyValue(v).trim() || '#fff',
    );
    const { width: w, height: h } = this.canvas;
    const scale = Math.min(w, h) / 360;
    for (let i = 0; i < n; i++) {
      const angle = -Math.PI / 2 + (Math.random() - 0.5) * Math.PI * 1.6;
      const speed = (0.25 + Math.random() * 0.55) * scale;
      this.parts.push({
        x: w / 2,
        y: h * 0.45,
        vx: Math.cos(angle) * speed,
        vy: Math.sin(angle) * speed,
        rot: Math.random() * Math.PI,
        vr: (Math.random() - 0.5) * 0.02,
        size: (5 + Math.random() * 7) * scale,
        color: colors[i % colors.length] ?? '#fff',
        age: 0,
        life: 1100 + Math.random() * 700,
      });
    }
    if (this.frame === 0) {
      this.last = performance.now();
      this.frame = requestAnimationFrame(this.draw);
    }
  }

  clear(): void {
    cancelAnimationFrame(this.frame);
    this.frame = 0;
    this.parts = [];
    this.canvas.getContext('2d')?.clearRect(0, 0, this.canvas.width, this.canvas.height);
    this.canvas.hidden = true;
  }

  private fit(): CanvasRenderingContext2D | null {
    const r = this.host.getBoundingClientRect();
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const w = Math.max(1, Math.round(r.width * dpr));
    const h = Math.max(1, Math.round(r.height * dpr));
    if (this.canvas.width !== w || this.canvas.height !== h) {
      this.canvas.width = w;
      this.canvas.height = h;
    }
    this.canvas.hidden = false;
    return this.canvas.getContext('2d');
  }

  private readonly draw = (now: number): void => {
    const ctx = this.canvas.getContext('2d');
    if (ctx === null) return;
    const dt = Math.min(40, now - this.last);
    this.last = now;
    const g = 0.0011 * (this.canvas.height / 360);
    ctx.clearRect(0, 0, this.canvas.width, this.canvas.height);
    this.parts = this.parts.filter((p) => (p.age += dt) < p.life);
    for (const p of this.parts) {
      p.vy += g * dt;
      p.x += p.vx * dt;
      p.y += p.vy * dt;
      p.rot += p.vr * dt;
      drawShard(ctx, p);
    }
    if (this.parts.length === 0) {
      this.clear();
      return;
    }
    this.frame = requestAnimationFrame(this.draw);
  };
}

interface Part {
  x: number;
  y: number;
  vx: number;
  vy: number;
  rot: number;
  vr: number;
  size: number;
  color: string;
  age: number;
  life: number;
}

/** 一片晶屑：細長的菱形，最後三分之一淡出。 */
function drawShard(ctx: CanvasRenderingContext2D, p: Part): void {
  const k = p.age / p.life;
  ctx.save();
  ctx.globalAlpha = k < 0.66 ? 1 : (1 - k) / 0.34;
  ctx.translate(p.x, p.y);
  ctx.rotate(p.rot);
  ctx.fillStyle = p.color;
  ctx.beginPath();
  ctx.moveTo(0, -p.size);
  ctx.lineTo(p.size * 0.42, 0);
  ctx.lineTo(0, p.size);
  ctx.lineTo(-p.size * 0.42, 0);
  ctx.closePath();
  ctx.fill();
  ctx.restore();
}
