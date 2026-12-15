// 鎖定重轉的播放（game-rules §12.5，時間照 §16）：蓋在轉輪上的一層格子。鎖住的格子是晶簇與它值多少積分，
// 空格一起轉、由左到右逐輪停。每一轉都一樣長，沒有慢停或「差一格」的演出；結果早就定了，快停與略過只讓演出提早結束。
import type { HoldRespin, Round, TitleView } from '../shared/domain';
import { holdPlan } from '../shared/respin';
import type { HoldPlan, HoldStep } from '../shared/respin';
import type { FeatureHooks, TakeoverPlayer } from './player';
import { holdCounterText, holdEndText, holdLabel, holdTriggerText } from './holdCopy';
import { holdHelpHtml } from './holdHelp';
import { symbolImg } from './symbols';

/** 觸發後的展示。 */
const SHOW_MS = 1200;
const SPIN_MS = 600;
const STAGGER_MS = 100;
const GAP_MS = 400;
const FRESH_MS = 600;
const FADE_MS = 300;
/** 播完或略過之後，結果先留在畫面上才收下一局（§16）。 */
const AFTER_MS = 2000;

const fmt = (n: number): string => n.toLocaleString('en-US');

export class Hold implements TakeoverPlayer {
  readonly takeover = true;
  readonly el: HTMLElement;
  readonly panel = null;
  readonly side = null;
  readonly lockMs = SHOW_MS;
  readonly afterMs = AFTER_MS;
  readonly betLock = '重轉中不能改押注';
  private readonly cells: readonly HTMLElement[];
  /** 推進播放的計時；快停與略過會取消。 */
  private timers: number[] = [];
  /** 新鎖住的標示這類效果的計時；只有 clear 取消，快停不會讓標示卡住。 */
  private effects: number[] = [];
  /** 這一轉還沒停下的空格。 */
  private readonly pending = new Set<number>();
  private plan: HoldPlan | null = null;
  private hooks: FeatureHooks | null = null;
  /** 正在播第幾轉（0 是觸發的展示）；-1 是沒有在播。 */
  private at = -1;
  private spinning = false;

  constructor(
    private readonly t: TitleView,
    private readonly f: HoldRespin,
    private readonly still: () => boolean,
  ) {
    this.el = document.createElement('div');
    this.el.className = 'hold';
    this.el.hidden = true;
    this.el.style.gridTemplateColumns = `repeat(${t.reels}, minmax(0, 1fr))`;
    this.el.style.gridTemplateRows = `repeat(${t.rows}, minmax(0, 1fr))`;
    // 盤面的索引是第 1 輪由上到下、再第 2 輪；格子照（列、輪）放進格線。
    this.cells = Array.from({ length: t.reels * t.rows }, (_, i) => {
      const c = document.createElement('div');
      c.className = 'h';
      c.style.gridColumn = String(Math.floor(i / t.rows) + 1);
      c.style.gridRow = String((i % t.rows) + 1);
      this.el.append(c);
      return c;
    });
  }

  /** 從觸發到播完（或略過）之間是 true。 */
  get playing(): boolean {
    return this.at >= 0;
  }

  /** 空格正在轉：這時才收快停。 */
  get stoppable(): boolean {
    return this.spinning;
  }

  plays(r: Round): boolean {
    return holdPlan(r, this.f) !== null;
  }

  play(r: Round, hooks: FeatureHooks): void {
    const plan = holdPlan(r, this.f);
    if (plan === null) return;
    this.clear();
    this.plan = plan;
    this.hooks = hooks;
    this.el.hidden = false;
    this.el.classList.toggle('still', this.still());
    this.paint(plan.start, plan.start.fresh);
    this.at = 0;
    this.report(0, plan.start);
    this.later(SHOW_MS, () => {
      this.next();
    });
  }

  /** 這一轉的空格立刻停下，下一轉照常播。 */
  quickStop(): void {
    const s = this.current();
    if (!this.spinning || s === null) return;
    this.cancelTimers();
    this.landed(s);
  }

  /** 直接顯示最後的盤面，演出結束。 */
  skip(): void {
    const p = this.plan;
    if (p === null || !this.playing) return;
    this.cancelTimers();
    this.spinning = false;
    const last = p.spins.at(-1) ?? p.start;
    this.pending.clear();
    this.paint(last, []);
    this.end(p.spins.length, last);
  }

  /** 不播，直接畫出最後的盤面（重連後帶回的局）。 */
  show(r: Round): void {
    const plan = holdPlan(r, this.f);
    this.clear();
    if (plan === null) return;
    this.el.hidden = false;
    this.paint(plan.spins.at(-1) ?? plan.start, []);
  }

  label(r: Round): string {
    const plan = holdPlan(r, this.f);
    return plan === null ? '贏分' : holdLabel(plan);
  }

  endText(r: Round): string {
    const plan = holdPlan(r, this.f);
    return plan === null ? '' : holdEndText(plan);
  }

  help(lineBet: number, units: number): string {
    return holdHelpHtml(this.t, this.f, lineBet, units);
  }

  /**
   * 一步播完，交給主畫面：大字是路數贏分加鎖住的積分；觸發那一步寫觸發的一行，之後寫剩幾次與鎖住幾格。
   * 出新的就補回次數，提示行閃一下；用「這一轉有新鎖住的格子」判斷，不比剩餘次數：第一轉就出新的時次數是 3 → 3，數字沒變也要標。
   */
  private report(n: number, s: HoldStep): void {
    const p = this.plan;
    if (p === null) return;
    this.hooks?.step(
      p.base + s.sum,
      n === 0 ? holdTriggerText(this.t, s) : holdCounterText(this.t, s, p),
      n > 0 && s.fresh.length > 0,
    );
  }

  clear(): void {
    this.cancelTimers();
    for (const id of this.effects) clearTimeout(id);
    this.effects = [];
    this.pending.clear();
    this.plan = null;
    this.hooks = null;
    this.at = -1;
    this.spinning = false;
    this.el.hidden = true;
    for (const c of this.cells) {
      c.className = 'h';
      c.replaceChildren();
    }
  }

  private current(): HoldStep | null {
    return this.plan?.spins[this.at - 1] ?? null;
  }

  private next(): void {
    const p = this.plan;
    if (p === null) return;
    const before = p.spins[this.at - 1] ?? p.start;
    const s = p.spins[this.at];
    if (s === undefined) {
      this.end(this.at, before);
      return;
    }
    this.at++;
    this.spinning = true;
    if (this.still()) {
      before.credits.forEach((c, i) => {
        if (c === 0) this.pending.add(i);
      });
      // 減少動態：不轉，等同一段時間後直接淡入這一轉結束的面額。
      this.later(SPIN_MS, () => {
        this.landed(s);
      });
      return;
    }
    before.credits.forEach((c, i) => {
      if (c !== 0) return;
      this.pending.add(i);
      this.cells[i]?.classList.add('turn');
    });
    for (let r = 0; r < this.t.reels; r++) {
      this.later(SPIN_MS + STAGGER_MS * r, () => {
        this.stopReel(r, s);
        if (r === this.t.reels - 1) this.landed(s);
      });
    }
  }

  /** 這一轉全部停好。 */
  private landed(s: HoldStep): void {
    this.spinning = false;
    for (let r = 0; r < this.t.reels; r++) this.stopReel(r, s);
    this.report(this.at, s);
    this.later(GAP_MS, () => {
      this.next();
    });
  }

  private end(n: number, last: HoldStep): void {
    const hooks = this.hooks;
    this.report(n, last);
    this.at = -1;
    hooks?.done();
  }

  private stopReel(reel: number, s: HoldStep): void {
    for (let row = 0; row < this.t.rows; row++) {
      const i = reel * this.t.rows + row;
      if (!this.pending.delete(i)) continue;
      this.cells[i]?.classList.remove('turn');
      this.cell(i, s.credits[i] ?? 0, s.fresh.includes(i));
    }
  }

  private paint(s: HoldStep, fresh: readonly number[]): void {
    s.credits.forEach((c, i) => {
      this.cells[i]?.classList.remove('turn');
      this.cell(i, c, fresh.includes(i));
    });
  }

  private cell(i: number, credits: number, fresh: boolean): void {
    const c = this.cells[i];
    if (c === undefined) return;
    c.classList.toggle('on', credits > 0);
    if (credits === 0) {
      c.replaceChildren();
      return;
    }
    if (c.dataset['v'] !== String(credits) || c.childElementCount === 0) {
      c.innerHTML = `${symbolImg(this.t.id, this.f.symbol)}<b>${fmt(credits)}</b>`;
      c.dataset['v'] = String(credits);
    }
    if (!fresh) return;
    c.classList.add('new');
    if (this.still()) c.animate({ opacity: [0, 1] }, FADE_MS);
    this.effects.push(
      window.setTimeout(() => {
        c.classList.remove('new');
      }, FRESH_MS),
    );
  }

  private later(ms: number, f: () => void): void {
    this.timers.push(window.setTimeout(f, ms));
  }

  private cancelTimers(): void {
    for (const id of this.timers) clearTimeout(id);
    this.timers = [];
  }
}
