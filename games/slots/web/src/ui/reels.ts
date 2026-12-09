// 轉輪的動畫：按下立刻轉，結果到了、而且轉滿最短時間後，由左到右依序停。停輪的節奏與結果無關（game-rules §12.2）。
import { stripIds } from '../shared/title';
import type { Board, TitleView, Win } from '../shared/domain';
import { hasSymbol, symbolSvg } from './symbols';

/** 轉動的節奏：最短轉動與停輪間隔（game-rules §16）。 */
export interface Pace {
  readonly minSpinMs: number;
  readonly staggerMs: number;
}

const BASE_PACE: Pace = { minSpinMs: 1000, staggerMs: 150 };
/** 免費遊戲每一轉（§12.4）。 */
export const FREE_PACE: Pace = { minSpinMs: 600, staggerMs: 100 };

const SETTLE_MS = 300;
const RAMP_MS = 140;
const CELLS_PER_MS = 0.027;
const FADE_MS = 300;

const mod = (a: number, n: number): number => ((a % n) + n) % n;

interface Reel {
  readonly strip: HTMLElement;
  cells: readonly HTMLElement[];
  length: number;
  readonly extra: number;
  /** 最上面那一列的位置，單位是格。 */
  y: number;
  stopping: { readonly at: number; readonly distance: number } | null;
}

interface Spin {
  readonly startedAt: number;
  last: number;
  round: Board | null;
  pace: Pace;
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
  /** 目前轉動時看到的輪帶（每輪的符號 id）。 */
  private ids: readonly (readonly string[])[];
  /** 停著的盤面；換輪帶時補畫回去，畫面不閃。 */
  private board: Board | null = null;

  constructor(
    private readonly t: TitleView,
    private readonly still: () => boolean,
  ) {
    this.el = document.createElement('div');
    this.el.className = 'reels';
    this.el.style.gridTemplateColumns = `repeat(${t.reels}, 1fr)`;
    const extra = t.rows + 1; // 輪帶後面補幾格，捲到底時才接得上
    this.ids = stripIds(t);
    this.reels = this.ids.map((ids, r) => {
      const reel = document.createElement('div');
      reel.className = 'reel';
      const strip = document.createElement('div');
      strip.className = 'strip';
      reel.append(strip);
      this.el.append(reel);
      const out: Reel = {
        strip,
        cells: [],
        length: 0,
        extra,
        y: this.stops[r] ?? 0,
        stopping: null,
      };
      fill(out, ids, t.rows);
      return out;
    });
    this.overlay = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    this.overlay.classList.add('ln');
    this.overlay.setAttribute('viewBox', `0 0 ${t.reels * 100} ${t.rows * 100}`);
    this.overlay.setAttribute('preserveAspectRatio', 'none');
    this.el.append(this.overlay);
    this.reels.forEach(place);
  }

  /** 換一組轉動時看到的輪帶（免費遊戲有自己的輪帶）；停住的盤面照舊是伺服器開的。 */
  useStrips(ids: readonly (readonly string[])[]): void {
    if (ids === this.ids) return;
    this.ids = ids;
    this.reels.forEach((r, i) => {
      fill(r, ids[i] ?? [], this.t.rows);
      if (this.board !== null) this.paint(this.board, i);
      place(r);
    });
  }

  get rolling(): boolean {
    return this.spin !== null;
  }

  roll(): void {
    if (this.spin !== null) return;
    this.clear();
    const now = performance.now();
    this.spin = {
      startedAt: now,
      last: now,
      round: null,
      pace: BASE_PACE,
      stopAt: Infinity,
      done: () => undefined,
    };
    for (const r of this.reels) r.stopping = null;
    this.el.classList.toggle('still', this.still());
    requestAnimationFrame(this.tick);
  }

  /** 結果到了：停在這個盤面（基本局或免費遊戲的一轉），全部停好呼叫 done。 */
  land(round: Board, done: () => void, pace: Pace = BASE_PACE): void {
    this.roll();
    const s = this.spin;
    if (s?.round !== null) return;
    s.round = round;
    s.pace = pace;
    s.done = done;
    s.stopAt = Math.max(performance.now(), s.startedAt + pace.minSpinMs);
  }

  /** 不播動畫，直接停在這個盤面（略過免費遊戲的播放）；還在轉的不會再呼叫 done。 */
  show(b: Board): void {
    this.spin = null;
    this.clear();
    this.el.classList.remove('still');
    this.stops = b.stops;
    this.board = b;
    this.reels.forEach((r, i) => {
      this.paint(b, i);
      r.y = b.stops[i] ?? 0;
      place(r);
    });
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
      if (s.round === null || t < s.stopAt + s.pace.staggerMs * i) {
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

  private finish(s: Spin, round: Board): void {
    this.spin = null;
    this.stops = round.stops;
    this.board = round;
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
  private paint(round: Board, reel: number): void {
    const r = this.reels[reel];
    if (r === undefined) return;
    const top = mod(round.stops[reel] ?? 0, r.length);
    for (let row = 0; row < this.t.rows; row++) {
      const id = round.window[reel * this.t.rows + row] ?? '';
      const c = r.cells[top + row];
      if (c !== undefined && hasSymbol(this.t.id, id)) c.innerHTML = symbolSvg(id);
    }
  }
}

/** 把一輪的格子換成這條輪帶，後面補 extra 格接回開頭。 */
function fill(r: Reel, ids: readonly string[], rows: number): void {
  r.strip.style.height = `${((ids.length + r.extra) / rows) * 100}%`;
  r.cells = [...ids, ...ids.slice(0, r.extra)].map((id) => {
    const c = document.createElement('div');
    c.className = 'c';
    c.style.height = `${100 / (ids.length + r.extra)}%`;
    c.innerHTML = symbolSvg(id);
    return c;
  });
  r.length = ids.length;
  r.strip.replaceChildren(...r.cells);
}

function place(r: Reel): void {
  r.strip.style.transform = `translateY(${(-mod(r.y, r.length) / (r.length + r.extra)) * 100}%)`;
}

function easeOutBack(k: number): number {
  const c = 1.1;
  return 1 + (c + 1) * (k - 1) ** 3 + c * (k - 1) ** 2;
}
