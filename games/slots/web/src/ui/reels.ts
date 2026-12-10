// 轉輪的動畫：按下立刻轉，結果到了、而且轉滿最短時間後，由左到右依序停。停輪的節奏與結果無關（game-rules §12.2）。
import { stripIds } from '../shared/title';
import type { Round, TitleView, Win } from '../shared/domain';
import { hasSymbol, symbolImg } from './symbols';

const MIN_SPIN_MS = 1000;
const STAGGER_MS = 150;
const SETTLE_MS = 300;
const RAMP_MS = 140;
const CELLS_PER_MS = 0.027;
const FADE_MS = 300;
/** 中獎連線由第一輪畫到最後一輪（art-direction §6）。 */
const LINE_MS = 600;

const mod = (a: number, n: number): number => ((a % n) + n) % n;

interface Reel {
  readonly strip: HTMLElement;
  readonly cells: readonly HTMLElement[];
  readonly length: number;
  readonly extra: number;
  /** 最上面那一列的位置，單位是格。 */
  y: number;
  stopping: { readonly at: number; readonly distance: number } | null;
}

interface Spin {
  readonly startedAt: number;
  last: number;
  round: Round | null;
  /** 第 1 輪開始停的時間。 */
  stopAt: number;
  done: () => void;
}

export class Reels {
  readonly el: HTMLElement;
  private readonly reels: readonly Reel[];
  private readonly overlay: SVGSVGElement;
  private spin: Spin | null = null;
  private stops: readonly number[] = [12, 14, 24, 6, 11];

  constructor(
    private readonly t: TitleView,
    private readonly still: () => boolean,
  ) {
    this.el = document.createElement('div');
    this.el.className = 'reels';
    this.el.style.gridTemplateColumns = `repeat(${t.reels}, 1fr)`;
    const extra = t.rows + 1; // 輪帶後面補幾格，捲到底時才接得上
    this.reels = stripIds(t).map((ids, r) => {
      const reel = document.createElement('div');
      reel.className = 'reel';
      const strip = document.createElement('div');
      strip.className = 'strip';
      strip.style.height = `${((ids.length + extra) / t.rows) * 100}%`;
      const cells = [...ids, ...ids.slice(0, extra)].map((id) => {
        const c = document.createElement('div');
        c.className = 'c';
        c.style.height = `${100 / (ids.length + extra)}%`;
        c.innerHTML = symbolImg(t.id, id);
        return c;
      });
      strip.append(...cells);
      reel.append(strip);
      this.el.append(reel);
      return { strip, cells, length: ids.length, extra, y: this.stops[r] ?? 0, stopping: null };
    });
    this.overlay = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    this.overlay.classList.add('ln');
    this.overlay.setAttribute('viewBox', `0 0 ${t.reels * 100} ${t.rows * 100}`);
    this.overlay.setAttribute('preserveAspectRatio', 'none');
    this.el.append(this.overlay);
    this.reels.forEach(place);
  }

  get rolling(): boolean {
    return this.spin !== null;
  }

  roll(): void {
    if (this.spin !== null) return;
    this.clear();
    const now = performance.now();
    this.spin = { startedAt: now, last: now, round: null, stopAt: Infinity, done: () => undefined };
    for (const r of this.reels) r.stopping = null;
    this.el.classList.toggle('still', this.still());
    requestAnimationFrame(this.tick);
  }

  /** 結果到了：停在這一局的盤面，全部停好呼叫 done。 */
  land(round: Round, done: () => void): void {
    this.roll();
    const s = this.spin;
    if (s?.round !== null) return;
    s.round = round;
    s.done = done;
    s.stopAt = Math.max(performance.now(), s.startedAt + MIN_SPIN_MS);
  }

  /** 這一局沒有成立：停回轉動前的盤面。 */
  cancel(): void {
    this.spin = null;
    this.el.classList.remove('still');
    this.reels.forEach((r, i) => {
      r.y = this.stops[i] ?? 0;
      place(r);
    });
  }

  /** 標出中獎的格子：固定線另外畫線；路數標出前 count 輪的該符號與百搭；scatter 標出盤面上全部。 */
  light(wins: readonly Win[], window: readonly string[]): void {
    this.clear();
    if (wins.length === 0) return;
    this.el.classList.add('lit');
    const ev = this.t.evaluation;
    if (ev.kind === 'lines') {
      this.overlay.innerHTML = wins
        .map((w) => {
          const rows = (ev.lines[w.line - 1] ?? []).slice(0, w.count);
          rows.forEach((row, r) => this.cell(r, row)?.classList.add('on'));
          const pts = rows.map((row, r) => `${r * 100 + 50},${row * 100 + 50}`).join(' ');
          return `<polyline class="k" points="${pts}"/><polyline points="${pts}"/>`;
        })
        .join('');
      if (!this.still()) {
        this.overlay.animate(
          { clipPath: ['inset(0 100% 0 0)', 'inset(0 0 0 0)'] },
          {
            duration: LINE_MS,
            easing: 'cubic-bezier(0.2, 0, 0, 1)',
          },
        );
      }
      return;
    }
    const kind = new Map(this.t.symbols.map((s) => [s.id, s.kind]));
    for (const w of wins) {
      const scatter = kind.get(w.symbol) === 'scatter';
      for (let reel = 0; reel < (scatter ? this.t.reels : w.count); reel++) {
        for (let row = 0; row < this.t.rows; row++) {
          const id = window[reel * this.t.rows + row] ?? '';
          if (id === w.symbol || (!scatter && kind.get(id) === 'wild')) {
            this.cell(reel, row)?.classList.add('on');
          }
        }
      }
    }
  }

  private clear(): void {
    this.el.classList.remove('lit');
    this.overlay.innerHTML = '';
    for (const c of this.el.querySelectorAll('.c.on')) c.classList.remove('on');
  }

  private cell(reel: number, row: number): HTMLElement | undefined {
    const r = this.reels[reel];
    return r?.cells[mod(this.stops[reel] ?? 0, r.length) + row];
  }

  private readonly tick = (t: number): void => {
    const s = this.spin;
    if (s === null) return;
    if (this.still()) {
      if (s.round !== null && t >= s.stopAt) this.finish(s, s.round);
      else requestAnimationFrame(this.tick);
      return;
    }
    const dt = Math.max(0, Math.min(40, t - s.last));
    s.last = t;
    let stopped = 0;
    this.reels.forEach((r, i) => {
      if (s.round === null || t < s.stopAt + STAGGER_MS * i) {
        r.y -= CELLS_PER_MS * dt * Math.min(1, Math.max(0, t - s.startedAt) / RAMP_MS);
      } else {
        const target = s.round.stops[i] ?? 0;
        if (r.stopping === null) {
          this.paint(s.round, i);
          r.stopping = { at: t, distance: 2 + mod(r.y, 1) };
        }
        const k = Math.min(1, (t - r.stopping.at) / SETTLE_MS);
        r.y = target + r.stopping.distance * (1 - easeOutBack(k));
        if (k === 1) {
          r.y = target;
          stopped++;
        }
      }
      place(r);
    });
    if (s.round !== null && stopped === this.t.reels) this.finish(s, s.round);
    else requestAnimationFrame(this.tick);
  };

  private finish(s: Spin, round: Round): void {
    this.spin = null;
    this.stops = round.stops;
    this.reels.forEach((r, i) => {
      this.paint(round, i);
      r.y = round.stops[i] ?? 0;
      place(r);
    });
    if (this.still()) {
      this.el.classList.remove('still');
      this.el.animate({ opacity: [0, 1] }, FADE_MS);
    }
    s.done();
  }

  /** 把伺服器的盤面寫進會停住的那幾格：畫面上的一定是伺服器開的盤面，輪帶資料只是轉動時的樣子。 */
  private paint(round: Round, reel: number): void {
    const r = this.reels[reel];
    if (r === undefined) return;
    const top = mod(round.stops[reel] ?? 0, r.length);
    for (let row = 0; row < this.t.rows; row++) {
      const id = round.window[reel * this.t.rows + row] ?? '';
      const c = r.cells[top + row];
      if (c !== undefined && hasSymbol(this.t.id, id)) c.innerHTML = symbolImg(this.t.id, id);
    }
  }
}

function place(r: Reel): void {
  r.strip.style.transform = `translateY(${(-mod(r.y, r.length) / (r.length + r.extra)) * 100}%)`;
}

function easeOutBack(k: number): number {
  const c = 1.1;
  return 1 + (c + 1) * (k - 1) ** 3 + c * (k - 1) ** 2;
}
