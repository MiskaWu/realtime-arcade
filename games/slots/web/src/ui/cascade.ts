// 連消的播放（game-rules §12.6，時間照 §16）：蓋在轉輪上的一層格子，加上贏分面板裡常駐的倍數軌。
// 每一次掉落：中獎的格子碎開、留下的往下掉、空位由上方補入，停一下再標出這一次的中獎。節奏固定，與結果無關；
// 結果早就定了，快停只讓這一次的動畫跑完，略過直接顯示最後一盤。盤面一律照紀錄上的畫（shared/cascade.ts）。
import { cascadePlan } from '../shared/cascade';
import type { CascadeBoard, CascadePlan } from '../shared/cascade';
import type { Cascade, Round, TitleView } from '../shared/domain';
import { cascadeEndText, cascadeLabel, cascadeStepText } from './cascadeCopy';
import { cascadeHelpHtml } from './cascadeHelp';
import type { FeatureHooks, TakeoverPlayer } from './player';
import { symbolImg } from './symbols';

/** 基本局標出中獎之後，第一次掉落之前。 */
const SHOW_MS = 800;
const BURST_MS = 300;
const FALL_MS = 400;
const HOLD_MS = 600;
const FADE_MS = 300;
/** 播完或略過之後，結果先留在畫面上才收下一局。 */
const AFTER_MS = 2000;

type Phase = 'idle' | 'show' | 'burst' | 'fall' | 'hold';

export class CascadePlayer implements TakeoverPlayer {
  readonly takeover = true;
  readonly el: HTMLElement;
  readonly panel: HTMLElement;
  readonly side = null;
  readonly lockMs = SHOW_MS;
  readonly afterMs = AFTER_MS;
  readonly betLock = '連消中不能改押注';
  private readonly cells: readonly HTMLElement[];
  private readonly rungs: readonly HTMLElement[];
  private timers: number[] = [];
  private plan: CascadePlan | null = null;
  private hooks: FeatureHooks | null = null;
  /** 正在播第幾盤（0 是基本局）；-1 是沒有在播。 */
  private at = -1;
  private phase: Phase = 'idle';

  constructor(
    private readonly t: TitleView,
    private readonly f: Cascade,
    private readonly still: () => boolean,
  ) {
    this.el = document.createElement('div');
    this.el.className = 'casc';
    this.el.hidden = true;
    this.el.style.gridTemplateColumns = `repeat(${String(t.reels)}, minmax(0, 1fr))`;
    this.el.style.gridTemplateRows = `repeat(${String(t.rows)}, minmax(0, 1fr))`;
    this.cells = Array.from({ length: t.reels * t.rows }, (_, i) => {
      // 和轉輪的格子同一個 class：符號的大小與每款的光暈規則（主題的 .c .sym）一起套用
      const c = document.createElement('div');
      c.className = 'c';
      c.style.gridColumn = String(Math.floor(i / t.rows) + 1);
      c.style.gridRow = String((i % t.rows) + 1);
      this.el.append(c);
      return c;
    });
    this.panel = document.createElement('ol');
    this.panel.className = 'ladder';
    this.panel.setAttribute('aria-label', '倍數軌');
    this.rungs = f.ladder.map((m) => {
      const li = document.createElement('li');
      li.textContent = `×${String(m)}`;
      this.panel.append(li);
      return li;
    });
    this.rung(0, true);
  }

  plays(r: Round): boolean {
    return r.subs.length > 0;
  }

  play(r: Round, hooks: FeatureHooks): void {
    const plan = cascadePlan(this.t, r, this.f);
    if (plan === null) return;
    this.clear();
    this.plan = plan;
    this.hooks = hooks;
    this.el.hidden = false;
    this.el.classList.toggle('still', this.still());
    this.at = 0;
    this.landed(0);
  }

  /** 這一次掉落的動畫立刻跑完，下一次照常播。 */
  quickStop(): void {
    if (this.phase !== 'burst' && this.phase !== 'fall') return;
    this.cancel();
    for (const c of this.cells) for (const a of c.getAnimations()) a.finish();
    this.landed(this.at);
  }

  /** 直接顯示最後一盤、倍數與總贏分，演出結束。 */
  skip(): void {
    const p = this.plan;
    if (p === null || this.at < 0) return;
    this.cancel();
    for (const c of this.cells) for (const a of c.getAnimations()) a.cancel();
    this.at = p.drops;
    this.paint(p.boards[p.drops], true);
    this.rung(p.boards[p.drops]?.step ?? 0, true);
    this.end();
  }

  /** 不播，直接畫出最後一盤（補看、重連後帶回的局）。 */
  show(r: Round): void {
    const plan = cascadePlan(this.t, r, this.f);
    this.clear();
    if (plan === null) return;
    this.el.hidden = false;
    const last = plan.boards[plan.drops];
    this.paint(last, true);
    this.rung(last?.step ?? 0, true);
  }

  clear(): void {
    this.cancel();
    this.plan = null;
    this.hooks = null;
    this.at = -1;
    this.phase = 'idle';
    this.el.hidden = true;
    for (const c of this.cells) {
      for (const a of c.getAnimations()) a.cancel();
      c.className = 'c';
      c.replaceChildren();
      delete c.dataset['id'];
    }
    this.rung(0, true);
  }

  label(r: Round, final: boolean): string {
    return cascadeLabel(r, final);
  }

  endText(r: Round): string {
    const p = cascadePlan(this.t, r, this.f);
    return p === null ? '' : cascadeEndText(r, p);
  }

  help(lineBet: number): string {
    return cascadeHelpHtml(this.t, this.f, lineBet);
  }

  /** 第 k 盤停好：標出這一盤的中獎、倍數軌亮到這一格，停一下再掉下一次。 */
  private landed(k: number): void {
    const p = this.plan;
    const b = p?.boards[k];
    if (p === null || b === undefined) return;
    this.phase = k === 0 ? 'show' : 'hold';
    this.paint(b, false);
    this.mark(b);
    this.rung(b.step, true);
    this.hooks?.step(b.sum, cascadeStepText(this.t, p, k), false);
    if (k === p.drops) {
      this.later(HOLD_MS, () => {
        this.end();
      });
      return;
    }
    this.later(k === 0 ? SHOW_MS : HOLD_MS, () => {
      this.burst(k);
    });
  }

  /** 第 k 盤中獎的格子碎開消失。 */
  private burst(k: number): void {
    const b = this.plan?.boards[k];
    if (b === undefined) return;
    this.phase = 'burst';
    this.at = k + 1;
    if (this.still()) {
      // 減少動態：不碎開也不掉落，標著細框停一下，下一盤直接淡入。
      this.later(BURST_MS + FALL_MS, () => {
        this.fall(k + 1);
      });
      return;
    }
    for (const i of b.hit) {
      this.cells[i]?.classList.add('gone');
      this.cells[i]?.animate(
        [
          { transform: 'scale(1)', opacity: 1, filter: 'brightness(1)' },
          { transform: 'scale(1.15)', opacity: 0.9, filter: 'brightness(1.8)', offset: 0.35 },
          { transform: 'scale(0.4)', opacity: 0, filter: 'brightness(2.4)' },
        ],
        { duration: BURST_MS, easing: 'ease-in', fill: 'forwards' },
      );
    }
    this.later(BURST_MS, () => {
      this.fall(k + 1);
    });
  }

  /** 第 k 盤掉進來：留下的往下掉、新補入的從上方掉進來。 */
  private fall(k: number): void {
    const b = this.plan?.boards[k];
    if (b === undefined) return;
    this.phase = 'fall';
    this.paint(b, false);
    if (this.still()) {
      // 減少動態：只有往下掉與新補入的格子淡入，沒動的格子不閃；新盤一出現就標出中獎、更新說明與倍數軌，
      // 文字不落後盤面（2026-12-16 介面審查：整盤從全暗淡入、說明慢 0.3 秒）
      b.fall.forEach((rows, i) => {
        if (rows > 0) this.cells[i]?.animate({ opacity: [0, 1] }, FADE_MS);
      });
      this.landed(k);
      return;
    }
    b.fall.forEach((rows, i) => {
      if (rows === 0) return;
      // 一格的高度是 100%（格子自己）加上格線間距，用 calc 帶上間距，掉的距離才剛好是幾格。
      this.cells[i]?.animate(
        [
          { transform: `translateY(calc(${String(-rows)} * (100% + var(--gap, 0px))))` },
          { transform: 'translateY(0)' },
        ],
        { duration: FALL_MS, easing: 'cubic-bezier(.45, 0, .85, .4)' },
      );
    });
    this.later(FALL_MS, () => {
      this.landed(k);
    });
  }

  private end(): void {
    const hooks = this.hooks;
    this.phase = 'idle';
    this.at = -1;
    hooks?.done();
  }

  /** 畫一盤；final 是播完之後留在畫面上的那一盤（不標中獎）。 */
  private paint(b: CascadeBoard | undefined, final: boolean): void {
    if (b === undefined) return;
    b.window.forEach((id, i) => {
      const c = this.cells[i];
      if (c === undefined) return;
      for (const a of c.getAnimations()) a.cancel();
      c.className = 'c';
      if (c.dataset['id'] !== id) {
        c.innerHTML = symbolImg(this.t.id, id);
        c.dataset['id'] = id;
      }
    });
    if (final) this.el.classList.add('done');
    else this.el.classList.remove('done');
  }

  /** 標出這一盤中獎的格子（下一次掉落會消除的）。 */
  private mark(b: CascadeBoard): void {
    for (const i of b.hit) this.cells[i]?.classList.add('hit');
  }

  /** 倍數軌亮到第 step 格；已經過的較暗，還沒到的只有外框（§12.6）。 */
  private rung(step: number, on: boolean): void {
    this.rungs.forEach((li, i) => {
      li.classList.toggle('on', on && i === step);
      li.classList.toggle('past', on && i < step);
    });
    const m = this.f.ladder[step] ?? 1;
    this.panel.setAttribute('aria-label', on ? `倍數軌：目前 ×${String(m)}` : '倍數軌');
  }

  private later(ms: number, f: () => void): void {
    this.timers.push(window.setTimeout(f, ms));
  }

  private cancel(): void {
    for (const id of this.timers) clearTimeout(id);
    this.timers = [];
  }
}
