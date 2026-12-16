// 收集條的播放（game-rules §12.7，時間照 §16）：停輪後盤面上每一顆花蜜標出、飛進蜂巢，對應的格子亮起、存量跟著加；
// 滿格時整條亮起，播完主畫面才送 Ack、換成伺服器的局後（歸零）。節奏與結果無關，不做「差一格」的慢停或提示。
// 減少動態時不播拖光與整條亮起：不演，格子直接換成局後。
// 蜂巢本身常駐在主畫面（side），亮幾格照伺服器的狀態（State.meter，停輪那一步才換成局後，§12.7 不預先亮格）；
// 播放中途畫的格子就是局前加上已經飛到的花蜜，飛完正好等於局後，和伺服器的狀態接得上。
import type { MeterParams, Round, TitleView } from '../shared/domain';
import type { State } from '../state/game';
import { hiveEndText, hiveLabel } from './hiveCopy';
import { meterHelpHtml, meterHtml } from './meter';
import type { CuePlayer, FeatureHooks, SidePanel } from './player';

/** 一顆花蜜飛進蜂巢。 */
const FLY_MS = 450;
/** 下一顆接著飛。 */
const STAGGER_MS = 120;
/** 最後一顆飛到之後停一下才往下。 */
const SETTLE_MS = 150;
/** 滿格時整條亮起。 */
const FULL_MS = 700;

export class Hive implements CuePlayer {
  readonly takeover = false;
  /** 蓋在轉輪上的一層：標出花蜜的格子。 */
  readonly el: HTMLElement;
  readonly panel = null;
  readonly side: SidePanel;
  private readonly box: HTMLElement;
  private readonly cells: readonly HTMLElement[];
  private timers: number[] = [];
  private sparks: HTMLElement[] = [];
  private hooks: FeatureHooks | null = null;

  constructor(
    private readonly t: TitleView,
    private readonly p: MeterParams,
    private readonly still: () => boolean,
  ) {
    this.el = document.createElement('div');
    this.el.className = 'nectar';
    this.el.hidden = true;
    this.el.style.gridTemplateColumns = `repeat(${String(t.reels)}, minmax(0, 1fr))`;
    this.el.style.gridTemplateRows = `repeat(${String(t.rows)}, minmax(0, 1fr))`;
    // 盤面的索引是第 1 輪由上到下、再第 2 輪；格子照（列、輪）放進格線。
    this.cells = Array.from({ length: t.reels * t.rows }, (_, i) => {
      const c = document.createElement('div');
      c.className = 'c';
      c.style.gridColumn = String(Math.floor(i / t.rows) + 1);
      c.style.gridRow = String((i % t.rows) + 1);
      this.el.append(c);
      return c;
    });
    this.box = document.createElement('div');
    this.box.className = 'box meter';
    this.box.dataset['testid'] = 'meter';
    this.side = {
      el: this.box,
      render: (s: State, before: State | null) => {
        if (before !== null && before.meter === s.meter) return;
        this.box.innerHTML = meterHtml(this.p, s.meter);
      },
    };
  }

  plays(r: Round): boolean {
    return (r.meter?.drops ?? 0) > 0;
  }

  play(r: Round, hooks: FeatureHooks): void {
    this.clear();
    const m = r.meter;
    const at = r.window.flatMap((s, i) => (s === this.p.symbol ? [i] : []));
    if (m === undefined || at.length === 0 || this.still()) {
      hooks.done();
      return;
    }
    this.hooks = hooks;
    this.el.hidden = false;
    for (const i of at) this.cells[i]?.classList.add('on');
    at.forEach((cell, k) => {
      // 第 k 顆飛進局前之後的下一格；滿格時多出來的花蜜飛進最後一格（值一起付出，§12.7）
      const target = Math.min(m.before.cells + k, this.p.cells - 1);
      this.later(k * STAGGER_MS, () => {
        this.fly(cell, target);
      });
      this.later(k * STAGGER_MS + FLY_MS, () => {
        this.fill(r, k + 1, target, k + 1 === at.length && m.paid > 0);
      });
    });
    const last = (at.length - 1) * STAGGER_MS + FLY_MS;
    this.later(last + (m.paid > 0 ? FULL_MS : SETTLE_MS), () => {
      this.end();
    });
  }

  show(): void {
    this.clear();
  }

  clear(): void {
    for (const id of this.timers) clearTimeout(id);
    this.timers = [];
    for (const s of this.sparks) s.remove();
    this.sparks = [];
    this.hooks = null;
    this.el.hidden = true;
    for (const c of this.cells) c.className = 'c';
  }

  label(r: Round): string | null {
    return hiveLabel(r);
  }

  endText(r: Round): string {
    return hiveEndText(r);
  }

  help(lineBet: number): string {
    return meterHelpHtml(this.t, this.p, lineBet);
  }

  private later(ms: number, f: () => void): void {
    this.timers.push(window.setTimeout(f, ms));
  }

  /** 一顆花蜜從盤面上的格子飛到蜂巢的那一格；畫面上找不到位置（例如被收起）就不飛，格子照樣亮。 */
  private fly(cell: number, target: number): void {
    const root = this.el.closest<HTMLElement>('.g');
    const from = this.cells[cell]?.getBoundingClientRect();
    const to = this.box
      .querySelector(`polygon[data-i="${String(target)}"]`)
      ?.getBoundingClientRect();
    if (root === null || from === undefined || to === undefined || to.width === 0) return;
    const o = root.getBoundingClientRect();
    const x0 = from.left + from.width / 2 - o.left;
    const y0 = from.top + from.height / 2 - o.top;
    const x1 = to.left + to.width / 2 - o.left;
    const y1 = to.top + to.height / 2 - o.top;
    const s = document.createElement('div');
    s.className = 'spark';
    s.setAttribute('aria-hidden', 'true');
    root.append(s);
    this.sparks.push(s);
    s.animate(
      [
        { transform: `translate(${String(x0)}px, ${String(y0)}px) scale(1.2)`, opacity: 1 },
        { transform: `translate(${String(x1)}px, ${String(y1)}px) scale(0.7)`, opacity: 0.9 },
      ],
      { duration: FLY_MS, easing: 'cubic-bezier(0.5, 0, 0.75, 0)', fill: 'forwards' },
    ).onfinish = () => {
      s.remove();
    };
  }

  /** 第 n 顆飛到：蜂巢畫成局前加上 n 顆（格數到滿就停在滿），飛進的那一格跳一下；最後一顆而且滿格時整條亮起。 */
  private fill(r: Round, n: number, target: number, full: boolean): void {
    const m = r.meter;
    if (m === undefined) return;
    const cells = m.before.cells + n;
    const banked = m.before.banked + n * this.p.value * r.lineBet;
    this.box.innerHTML = meterHtml(this.p, { cells, banked });
    this.box.querySelector(`polygon[data-i="${String(target)}"]`)?.classList.add('pop');
    if (full) this.box.querySelector('.hive')?.classList.add('full');
  }

  /** 演完：拿掉標示，交回主畫面送 Ack；蜂巢接著由伺服器的局後畫（滿格的局就是歸零）。 */
  private end(): void {
    const h = this.hooks;
    this.clear();
    h?.done();
  }
}
