// 主畫面（設計稿甲「霓虹夜街」）：把狀態畫出來，把玩家的操作交出去。
import { blocked, broke, canSkip, progress, shownBalance, totalBet } from '../state/game';
import type { State } from '../state/game';
import type { Board, Round, SymbolInfo, TitleView, Win } from '../shared/domain';
import { stripIds, symbolName } from '../shared/title';
import { flaggedText, freeLines, freeSummary, restartText, stopDialog } from './copy';
import { FREE_PACE, Reels } from './reels';
import { SpinKey } from './spinkey';
import { symbolDefs, symbolSvg } from './symbols';

export interface Actions {
  spin(): void;
  bet(lineBet: number): void;
  landed(): void;
  /** 略過免費遊戲的播放。 */
  skip(): void;
  reload(): void;
  /** 換一個新的訪客重新開始。 */
  restart(): void;
}

const COUNT_UP_MS = 500;
const CYCLE_MS = 1300;
/** 贏分是總押注的幾倍以上，數字會跳動。 */
const BIG_WIN = 10;
/** 送出後重送過就算「確認中」。 */
const CONFIRMING_TRIES = 1;
/** 免費遊戲：基本局停好後先停在觸發的盤面多久，之後兩轉之間停多久（game-rules §16）。 */
const FREE_START_MS = 1200;
const FREE_PAUSE_MS = 400;
/** 有免費遊戲的局播完或略過之後，結果至少留多久才收下一局（game-rules §16）。 */
const FREE_HOLD_MS = 2000;

const NOTICE: Readonly<Record<State['notice'], string>> = {
  '': '',
  unavailable: '維護中，請稍後再試',
  failed: '這一局沒有成立，積分沒有變動',
  conflict: '這個局號已經用過，積分沒有變動',
  insufficient: '積分不足，請調低線注',
};

const fmt = (n: number): string => n.toLocaleString('en-US');

function must(root: ParentNode, sel: string): HTMLElement {
  const e = root.querySelector<HTMLElement>(sel);
  if (e === null) throw new Error(`找不到 ${sel}`);
  return e;
}

const shell = (t: TitleView): string => `${symbolDefs(t.id)}<main class="g">
<header class="hd"><h1 class="sign">${t.name}</h1><p class="pts"><span class="notice" data-testid="points-only-notice"></span><span>測試版，更新時積分會重設</span></p><span class="conn" role="status"></span><button class="tool" type="button">說明</button></header>
<div class="mach"></div>
<div class="box bal"><span class="lb">餘額</span><span class="num" data-testid="balance"></span></div>
<div class="box win"><span class="lb"></span><span class="num" data-testid="win"></span><span class="why"></span></div>
<div class="box bet"><span class="lb"></span><div class="chips" role="group" aria-label="線注"></div></div>
<button class="spin" type="button" data-testid="spin">旋轉</button>
</main>
<section class="sheet" hidden role="dialog" aria-label="說明"><header><h2>說明</h2><span class="notice"></span><button type="button">關閉</button></header><div class="cols"></div></section>
<section class="stop" hidden role="alertdialog" aria-labelledby="stop-title" aria-describedby="stop-body stop-balance"><h2 id="stop-title"></h2><p id="stop-body"></p><dl class="sd"></dl><p class="bl" id="stop-balance"></p><p class="pn notice"></p><button type="button"></button></section>
<div class="sr" aria-live="polite"></div>`;

export class View {
  private readonly main: HTMLElement;
  private readonly spinButton: HTMLElement;
  private readonly sheet: HTMLElement;
  private readonly stop: HTMLElement;
  private readonly reels: Reels;
  private readonly still = window.matchMedia('(prefers-reduced-motion: reduce)');
  private state: State | null = null;
  private landing = '';
  private shown: Round | null = null;
  private cycle = 0;
  /** 已經念給讀屏的提醒，同一句不重念。 */
  private announced = '';
  /** 畫面上（正在轉或停著）的是第幾個盤面：0 是基本局，k 是第 k 轉免費遊戲。 */
  private board = 0;
  /** 那個盤面停好了沒。 */
  private boardLanded = false;
  /** 已經排下去的免費遊戲那一轉（局號/轉次），同一轉不重排。 */
  private playing = '';
  private pause = 0;
  private readonly baseStrips: readonly string[][];
  private readonly freeStrips: readonly string[][];
  /** 旋轉鍵換了意思（旋轉、略過播放、重新開始）之後短時間不收輸入。 */
  private readonly spinKey = new SpinKey(() => performance.now(), {
    'spin>skip': FREE_START_MS, // 觸發的展示期間不收略過
    'skip>spin': FREE_HOLD_MS, // 免費遊戲的結果先留在畫面上
  });
  /** 旋轉鍵不收輸入的時間到了，重畫一次讓它亮回來。 */
  private armTimer = 0;

  /** notice 是純積分聲明的文字（index.html 的 #points-only），每個畫面都放。 */
  constructor(
    private readonly root: HTMLElement,
    private readonly t: TitleView,
    private readonly act: Actions,
    notice: string,
  ) {
    root.innerHTML = shell(t);
    for (const e of root.querySelectorAll('.notice')) e.textContent = notice;
    this.main = must(root, '.g');
    this.spinButton = must(root, '.spin');
    this.sheet = must(root, '.sheet');
    this.stop = must(root, '.stop');
    this.reels = new Reels(t, () => this.still.matches);
    this.baseStrips = stripIds(t);
    this.freeStrips = t.freeGames === null ? this.baseStrips : stripIds(t, t.freeGames.strips);
    must(root, '.mach').append(this.reels.el);
    this.spinButton.addEventListener('click', () => {
      this.press();
    });
    must(root, '.tool').addEventListener('click', () => {
      this.toggleHelp(true);
    });
    must(this.sheet, 'button').addEventListener('click', () => {
      this.toggleHelp(false);
    });
    must(this.stop, 'button').addEventListener('click', () => {
      act.reload();
    });
    document.addEventListener('keydown', (e) => {
      this.key(e);
    });
  }

  render(s: State): void {
    const before = this.state;
    this.state = s;
    this.renderBets(s, before);
    if (s.phase === 'waiting' || s.phase === 'landing') this.renderSpin(s);
    else if (
      s.round !== null &&
      s.round !== this.shown &&
      (!this.reels.rolling || before?.phase === 'landing')
    ) {
      this.jump(s.round);
      this.showResult(s.round);
    } else if (before?.phase === 'waiting') this.abandon();
    this.text('.bal .num', fmt(shownBalance(s)));
    this.renderStatus(s);
    this.renderHalt(s);
  }

  private press(): void {
    if (this.state === null || !this.spinKey.ready()) return;
    if (canSkip(this.state)) this.act.skip();
    else if (this.canRestart(this.state)) this.act.restart();
    else this.act.spin();
  }

  /** 空白鍵等於旋轉；焦點在按鈕上時交給按鈕自己，按住不連轉。 */
  private key(e: KeyboardEvent): void {
    const onButton = e.target instanceof HTMLButtonElement;
    if (e.repeat && (e.code === 'Space' || e.key === 'Enter')) {
      e.preventDefault();
      return;
    }
    if (e.key === 'Escape' && !this.sheet.hidden) this.toggleHelp(false);
    if (e.code === 'Space' && !onButton && this.sheet.hidden && this.stop.hidden) {
      e.preventDefault();
      this.press();
    }
  }

  private renderBets(s: State, before: State | null): void {
    const chips = must(this.root, '.chips');
    if (before?.lineBets !== s.lineBets) {
      chips.replaceChildren(
        ...s.lineBets.map((v) => {
          const b = document.createElement('button');
          b.type = 'button';
          b.textContent = String(v);
          b.dataset['v'] = String(v);
          b.setAttribute('aria-label', `線注 ${v}`);
          b.addEventListener('click', () => {
            this.act.bet(v);
          });
          return b;
        }),
      );
    }
    for (const b of chips.querySelectorAll('button')) {
      b.setAttribute('aria-pressed', String(Number(b.dataset['v']) === s.lineBet));
      b.setAttribute('aria-disabled', String(s.phase !== 'idle'));
    }
    must(this.root, '.bet .lb').replaceChildren(
      span(`線注 ${s.lineBet}`),
      span(`總押注 ${fmt(totalBet(s))}`),
    );
  }

  private renderSpin(s: State): void {
    if (s.phase === 'landing' && s.round !== null && s.stopped >= 1) {
      this.playFree(s.round, s.stopped);
      return;
    }
    if (this.shown !== null || !this.reels.rolling) {
      clearInterval(this.cycle);
      this.shown = null;
      this.landing = '';
      this.main.classList.remove('won', 'big');
      this.text('.win .lb', '贏分');
      this.text('.win .num', '0');
      this.reels.useStrips(this.baseStrips);
      this.reels.roll();
    }
    const round = s.round;
    if (s.phase === 'landing' && round !== null && this.landing !== round.roundId) {
      this.landing = round.roundId;
      this.board = 0;
      this.boardLanded = false;
      this.reels.land(round, () => {
        this.boardLanded = true;
        this.act.landed();
      });
    }
  }

  /**
   * 免費遊戲（game-rules §12.4）：已經停好 k 個盤面時，先在停好的那一個（基本局或第 k-1 轉）標出贏分，
   * 停一下，再自動轉第 k 轉；停好就通知狀態層。結果早就到齊，這裡只決定播放的節奏。
   */
  private playFree(r: Round, k: number): void {
    const key = `${r.roundId}/${String(k)}`;
    if (this.playing === key) return;
    this.playing = key;
    const prev = board(r, k - 1);
    this.board = k - 1;
    this.boardLanded = true;
    this.reels.light(prev.wins, prev.window);
    this.hud(r);
    clearTimeout(this.pause);
    this.pause = window.setTimeout(
      () => {
        const next = r.freeSpins[k - 1];
        if (next === undefined || this.playing !== key) return;
        this.board = k;
        this.boardLanded = false;
        this.hud(r);
        this.reels.useStrips(this.freeStrips);
        this.reels.land(
          next,
          () => {
            this.boardLanded = true;
            this.hud(r);
            this.act.landed();
          },
          FREE_PACE,
        );
      },
      k === 1 ? FREE_START_MS : FREE_PAUSE_MS,
    );
  }

  /** 免費遊戲播放中常駐的進度：第幾轉、贏分倍數、累計贏分。 */
  private hud(r: Round): void {
    const p = progress(r, this.boardLanded ? this.board : this.board - 1);
    const rolling = !this.boardLanded && this.still.matches;
    const sc = r.wins.find((w) => this.kind(w.symbol) === 'scatter');
    const trigger =
      sc === undefined
        ? null
        : { name: symbolName(this.t, sc.symbol), count: sc.count, amount: sc.amount };
    const l = freeLines(this.board, p, this.t.freeGames?.multiplier ?? 1, rolling, trigger);
    this.text('.win .lb', l.label);
    this.text('.win .num', l.num);
    this.text('.why', l.why);
    if (this.board === 0) this.text('.sr', `送 ${String(p.of)} 轉免費遊戲`);
  }

  /** 結束或略過：不再排下一轉，轉輪直接停在最後的盤面。 */
  private jump(r: Round): void {
    clearTimeout(this.pause);
    this.playing = '';
    const last = r.freeSpins.length;
    if (this.reels.rolling || this.board !== last) this.reels.show(board(r, last));
    this.board = last;
    this.boardLanded = true;
  }

  /** 這一局沒有成立：轉輪停回原來的盤面，不當成結果。 */
  private abandon(): void {
    this.reels.cancel();
    this.shown = this.state?.round ?? null;
  }

  /** 整局的結果：總贏分和總押注比（§12.3）；有免費遊戲時盤面是最後一轉。 */
  private showResult(r: Round): void {
    this.shown = r;
    const won = r.totalWin >= r.totalBet;
    const last = board(r, r.freeSpins.length);
    this.text('.win .lb', r.totalWin > 0 && !won ? '回收' : '贏分');
    this.text('.sr', r.totalWin === 0 ? '沒有中獎' : `${won ? '贏' : '回收'} ${r.totalWin}`);
    this.reels.light(last.wins, last.window);
    this.main.classList.toggle('won', won);
    this.main.classList.toggle('big', r.totalWin >= r.totalBet * BIG_WIN);
    if (won && !this.still.matches && r.freeSpins.length === 0) this.countUp(r);
    else this.text('.win .num', fmt(r.totalWin));
    if (r.wins.length < 2 || r.freeSpins.length > 0) return;
    let i = 0;
    this.cycle = window.setInterval(() => {
      const w = r.wins[i++ % r.wins.length];
      if (w === undefined) return;
      this.reels.light([w], r.window);
      this.text('.why', this.describe(w));
    }, CYCLE_MS);
  }

  private countUp(r: Round): void {
    const start = performance.now();
    const tick = (t: number): void => {
      if (this.shown !== r) return;
      const k = Math.max(0, Math.min(1, (t - start) / COUNT_UP_MS));
      this.text('.win .num', fmt(Math.round(r.totalWin * k)));
      if (k < 1) requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  }

  private renderStatus(s: State): void {
    const why = blocked(s);
    const restart = this.canRestart(s);
    const skip = canSkip(s);
    this.spinKey.set(skip ? 'skip' : restart ? 'restart' : 'spin');
    this.spinButton.textContent = skip ? '略過播放' : restart ? '重新開始' : '旋轉';
    // 鍵剛換意思、還不收輸入時也停用：看得出按了沒用，不會有按下去的動畫。
    const wait = this.spinKey.wait();
    const off = (why !== null && !restart && !skip) || wait > 0;
    this.spinButton.setAttribute('aria-disabled', String(off));
    clearTimeout(this.armTimer);
    if (wait > 0) {
      this.armTimer = window.setTimeout(() => {
        if (this.state !== null) this.renderStatus(this.state);
      }, wait);
    }
    this.main.classList.toggle('rolling', s.phase === 'waiting' || s.phase === 'landing');
    this.main.classList.toggle('free', skip);
    this.main.classList.toggle('bonus', (s.round?.freeSpins.length ?? 0) > 0);
    const conn = must(this.root, '.conn');
    conn.textContent = s.online ? '連線正常' : s.phase === 'loading' ? '連線中' : '重新連線中';
    conn.dataset['ok'] = String(s.online);
    if (!skip) {
      const text = this.message(s, why, restart);
      // 上次暫停的局要讓人注意到：換成提醒的樣式，也念給讀屏。
      const alert = s.flagged !== null && (restart || text.startsWith('上一局'));
      must(this.root, '.why').dataset['tone'] = alert ? 'alert' : '';
      this.text('.why', text);
      if (alert && this.announced !== text) this.text('.sr', text);
      this.announced = alert ? text : '';
    }
  }

  private message(s: State, why: ReturnType<typeof blocked>, restart: boolean): string {
    if (restart) return restartText(s);
    if (s.phase === 'waiting' && s.tries >= CONFIRMING_TRIES) {
      return '正在確認這一局，不會重複扣分';
    }
    if (why === 'loading') return '準備中';
    if (why === 'offline') return '重新連線中';
    if (why === 'busy') return this.still.matches ? '轉動中' : '';
    if (s.notice !== '') return NOTICE[s.notice];
    if (why === 'insufficient') return NOTICE.insufficient;
    if (s.flagged !== null) return flaggedText(s.flagged, s.betUnits);
    const r = s.round;
    if (r === null) return '按旋轉開始';
    if (r.freeSpins.length > 0) return freeSummary(progress(r, r.freeSpins.length));
    const first = r.wins[0];
    if (first === undefined) return '沒有中獎';
    if (r.wins.length === 1) return this.describe(first);
    return `${r.wins.length} ${this.t.evaluation.kind === 'lines' ? '條線' : '組'}中獎`;
  }

  private renderHalt(s: State): void {
    const d = stopDialog(s);
    this.stop.hidden = d === null;
    this.main.inert = d !== null || !this.sheet.hidden;
    if (d === null) return;
    must(this.stop, 'h2').textContent = d.title;
    must(this.stop, '#stop-body').textContent = d.body;
    const sd = must(this.stop, '.sd');
    sd.replaceChildren(
      ...d.seeds.flatMap(([label, value]) => {
        const dt = document.createElement('dt');
        const dd = document.createElement('dd');
        dt.textContent = label;
        dd.textContent = value;
        return [dt, dd];
      }),
    );
    sd.hidden = d.seeds.length === 0;
    must(this.stop, '.bl').textContent = d.balance;
    must(this.stop, '.bl').hidden = d.balance === '';
    must(this.stop, 'button').textContent = d.button;
    must(this.stop, 'button').focus({ preventScroll: true });
  }

  private canRestart(s: State): boolean {
    return s.phase === 'idle' && s.online && broke(s);
  }

  private toggleHelp(on: boolean): void {
    if (on) must(this.sheet, '.cols').innerHTML = this.help();
    this.sheet.hidden = !on;
    this.main.inert = on;
    must(on ? this.sheet : this.root, on ? 'button' : '.tool').focus({
      preventScroll: true,
    });
  }

  private help(): string {
    const s = this.state;
    const lb = s?.lineBet ?? 1;
    const units = s?.betUnits ?? 0;
    const bets = s?.lineBets ?? [];
    const [a, b] = (s?.rtp ?? '').split('/').map(Number);
    const rtp = a !== undefined && b !== undefined ? `${((a / b) * 100).toFixed(2)}%` : '';
    const rows = this.t.symbols
      .map(
        (x) =>
          `<tr><td>${symbolSvg(x.id)}${x.name}</td>${x.pays.map((v) => `<td>${v === 0 ? '—' : fmt(v * lb)}</td>`).join('')}</tr>`,
      )
      .join('');
    const ev = this.t.evaluation;
    const lines =
      ev.kind !== 'lines'
        ? ''
        : `<div class="lines">${ev.lines
            .map(
              (l, n) =>
                `<div><svg viewBox="0 0 100 60"><polyline points="${l.map((r, i) => `${i * 20 + 10},${r * 20 + 10}`).join(' ')}"/></svg>${n + 1}</div>`,
            )
            .join('')}</div>`;
    const range =
      bets.length === 0 || units === 0
        ? ''
        : `每局總押注最少 ${fmt(Math.min(...bets) * units)}、最多 ${fmt(Math.max(...bets) * units)}。`;
    const per = ev.kind === 'lines' ? '' : '，每一路';
    return `<table><thead><tr><th>中獎積分（線注 ${lb}${per}）</th><th>3 連</th><th>4 連</th><th>5 連</th></tr></thead><tbody>${rows}</tbody></table><div><p>${this.t.rules}</p><p>${range}${rtp === '' ? '' : `理論回報率 ${rtp}，是長期平均，每種線注都一樣。`}</p>${lines}</div>`;
  }

  /** 一筆贏分的說明：固定線寫線號；路數只寫符號與連幾輪（路數不在紀錄裡，game-rules §9.1）。 */
  private describe(w: Win): string {
    const name = symbolName(this.t, w.symbol);
    if (this.t.evaluation.kind === 'lines')
      return `第 ${w.line} 線・${name} ${w.count} 連・${fmt(w.amount)}`;
    return `${name} ${w.count} ${this.kind(w.symbol) === 'scatter' ? '個' : '連'}・${fmt(w.amount)}`;
  }

  private kind(symbol: string): SymbolInfo['kind'] | undefined {
    return this.t.symbols.find((s) => s.id === symbol)?.kind;
  }

  private text(sel: string, t: string): void {
    const e = must(this.root, sel);
    if (e.textContent !== t) e.textContent = t;
  }
}

/** 一局的第 i 個盤面：0 是基本局，k 是第 k 轉免費遊戲。 */
function board(r: Round, i: number): Board {
  return i === 0 ? r : (r.freeSpins[i - 1] ?? r);
}

function span(t: string): HTMLSpanElement {
  const e = document.createElement('span');
  e.textContent = t;
  return e;
}
