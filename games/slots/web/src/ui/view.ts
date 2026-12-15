// 主畫面（設計稿甲「霓虹夜街」）：把狀態畫出來，把玩家的操作交出去。
import { blocked, broke, holdAfterLanding, shownBalance, totalBet } from '../state/game';
import type { State } from '../state/game';
import type { Round, TitleView, Win } from '../shared/domain';
import {
  LINK_BLOCKED,
  LOGIN_FAILED,
  confirmingText,
  flaggedText,
  linkText,
  replayText,
  restartText,
  startText,
  stopDialog,
} from './copy';
import { HISTORY_SHELL, HistorySheet } from './history';
import type { HistoryData } from './history';
import { winText } from './historyCopy';
import { holdPlan, isFeatureWin } from '../shared/respin';
import type { HoldPlan } from '../shared/respin';
import { Hold, SHOW_MS } from './hold';
import { holdCounterText, holdEndText, holdLabel, holdTriggerText } from './holdCopy';
import { holdHelpHtml } from './holdHelp';
import { Reels } from './reels';
import { LOBBY_LINK } from './lobby';
import { symbolImg } from './symbols';

export interface Actions {
  spin(): void;
  bet(lineBet: number): void;
  landed(): void;
  reload(): void;
  /** 回大廳（款式沒有開放時停止畫面的按鈕）。 */
  lobby(): void;
  /** 換一個新的訪客重新開始。 */
  restart(): void;
  /** 離線時馬上試一次重新連線。 */
  reconnect(): void;
  /** 讀紀錄頁（送 History）。 */
  history(): void;
  /** 要求換種子。 */
  reseed(): void;
}

const COUNT_UP_MS = 500;
const CYCLE_MS = 1300;
/** 贏分是總押注的幾倍以上，數字會跳動。 */
const BIG_WIN = 10;

/** 離線時旋轉鍵換成「重新連線」（§12.1 條件 2：「已離線」與重新連線按鈕）。 */
const canReconnect = (s: State): boolean => s.link === 'offline' && s.phase !== 'halted';
/** 鎖定重轉結束、主鍵換回旋轉後不收輸入（game-rules §16）。 */
const AFTER_HOLD_MS = 2000;
/** 次數補回時剩餘次數那一行的閃動（§12.5 的「新鎖住的標示」同長）。 */
const REFILL_MS = 600;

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

const shell = (t: TitleView): string => `<main class="g">
<header class="hd">${LOBBY_LINK}<h1 class="sign">${t.name}</h1><p class="pts"><span class="notice" data-testid="points-only-notice"></span><span>測試版，更新時積分會重設</span></p><span class="conn" role="status"></span><button class="tool rec" type="button">紀錄</button><button class="tool help" type="button">說明</button></header>
<div class="mach"></div>
<div class="box bal"><span class="lb">餘額</span><span class="num" data-testid="balance"></span></div>
<div class="box win"><span class="lb"></span><span class="num" data-testid="win"></span><span class="why"></span></div>
<div class="box bet"><span class="lb"></span><div class="chips" role="group" aria-label="線注"></div><button class="skip" type="button" data-testid="skip" hidden>略過全部</button></div>
<button class="spin" type="button" data-testid="spin">旋轉</button>
</main>
<section class="sheet" hidden role="dialog" aria-label="說明"><header><h2>說明</h2><span class="notice"></span><button type="button">關閉</button></header><div class="cols"></div></section>
${HISTORY_SHELL}
<section class="stop" hidden role="alertdialog" aria-labelledby="stop-title" aria-describedby="stop-body stop-balance"><h2 id="stop-title"></h2><p id="stop-body"></p><dl class="sd"></dl><p class="bl" id="stop-balance"></p><p class="pn notice"></p><button type="button"></button></section>
<div class="sr" aria-live="polite"></div>`;

export class View {
  private readonly main: HTMLElement;
  private readonly spinButton: HTMLElement;
  private readonly sheet: HTMLElement;
  private readonly stop: HTMLElement;
  private readonly reels: Reels;
  private readonly hist: HistorySheet;
  private readonly skipButton: HTMLElement;
  /** 有鎖定重轉的款式才有。 */
  private readonly hold: Hold | null;
  /** 正在播鎖定重轉的局。 */
  private holding: HoldPlan | null = null;
  /** 主鍵換意思之後，到這個時間之前不收輸入（performance.now()）。 */
  private lockUntil = 0;
  private readonly still = window.matchMedia('(prefers-reduced-motion: reduce)');
  private state: State | null = null;
  private landing = '';
  private shown: Round | null = null;
  private cycle = 0;
  /** 已經念給讀屏的提醒，同一句不重念。 */
  private announced = '';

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
    must(root, '.mach').append(this.reels.el);
    this.skipButton = must(root, '.skip');
    const f = t.feature;
    this.hold = f === undefined ? null : new Hold(t, f.symbol, () => this.still.matches);
    if (this.hold !== null) must(root, '.mach').append(this.hold.el);
    this.spinButton.addEventListener('click', () => {
      this.press();
    });
    this.skipButton.addEventListener('click', () => {
      if (this.locked()) return;
      this.hold?.skip();
    });
    must(root, '.help').addEventListener('click', () => {
      this.toggleHelp(true);
    });
    this.hist = new HistorySheet(
      root,
      t,
      {
        load: () => {
          act.history();
        },
        reseed: () => {
          act.reseed();
        },
      },
      () => {
        this.toggleHistory(false);
      },
    );
    must(root, '.rec').addEventListener('click', () => {
      this.toggleHistory(true);
    });
    must(this.sheet, 'button').addEventListener('click', () => {
      this.toggleHelp(false);
    });
    must(this.stop, 'button').addEventListener('click', () => {
      if (this.state?.halt === 'closed') {
        act.lobby();
        return;
      }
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
    else if (s.round !== null && s.round !== this.shown && !this.reels.rolling)
      this.showResult(s.round);
    else if (before?.phase === 'waiting') this.abandon();
    this.text('.bal .num', fmt(shownBalance(s)));
    this.renderStatus(s);
    this.renderHalt(s);
    this.hist.renderState(s, before);
  }

  /** 紀錄頁的資料（App 收到 HistoryPage 或等太久時）。 */
  renderHistory(d: HistoryData): void {
    this.hist.renderData(d);
  }

  private press(): void {
    if (this.state === null || this.locked()) return;
    if (this.holding !== null) {
      this.hold?.quickStop();
      return;
    }
    if (this.canRestart(this.state)) this.act.restart();
    else if (canReconnect(this.state)) this.act.reconnect();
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
    if (e.key === 'Escape' && this.hist.open) this.toggleHistory(false);
    if (
      e.code === 'Space' &&
      !onButton &&
      this.sheet.hidden &&
      !this.hist.open &&
      this.stop.hidden
    ) {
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
      ...(this.holding !== null
        ? [span('重轉中不能改押注')]
        : [span(`線注 ${s.lineBet}`), span(`總押注 ${fmt(totalBet(s))}`)]),
    );
  }

  private renderSpin(s: State): void {
    // 鎖定重轉播放中轉輪已經停了，但這一局還沒呈現完（階段仍是 landing），不能當成新的一局再轉一次。
    if (this.holding === null && (this.shown !== null || !this.reels.rolling)) {
      clearInterval(this.cycle);
      this.shown = null;
      this.landing = '';
      this.main.classList.remove('won', 'big');
      this.text('.win .lb', '贏分');
      this.text('.win .num', '0');
      this.hold?.clear();
      this.reels.roll();
    }
    const round = s.round;
    if (s.phase === 'landing' && round !== null && this.landing !== round.roundId) {
      this.landing = round.roundId;
      this.reels.land(round, () => {
        const hold = this.state === null ? 0 : holdAfterLanding(this.state);
        const plan = hold === 0 ? this.plan(round) : null;
        if (plan !== null) {
          this.playHold(round, plan);
          return;
        }
        if (hold === 0) {
          this.act.landed();
          return;
        }
        this.showResult(round);
        window.setTimeout(() => {
          this.act.landed();
        }, hold);
      });
    }
  }

  private plan(r: Round): HoldPlan | null {
    const f = this.t.feature;
    return f === undefined ? null : holdPlan(r, f);
  }

  /** 基本局停好之後自動播放每一轉，不要玩家再按；播完或略過才算呈現完，送出這一局的 Ack（§12.5）。 */
  private playHold(r: Round, plan: HoldPlan): void {
    const hold = this.hold;
    if (hold === null) return;
    this.holding = plan;
    this.lock(SHOW_MS);
    // 播放層蓋在轉輪上、空格半透明：轉輪上路數贏分的金黃框會透出來，像「新鎖住」又近中獎色（介面審查）。
    // 播放中不標，路數那一筆寫在贏分面板的標籤上。
    this.reels.light([], r.window);
    this.text('.win .lb', holdLabel(plan));
    this.skipButton.hidden = false;
    if (this.state !== null) this.renderBets(this.state, this.state);
    hold.play(plan, {
      step: (n, s) => {
        this.text('.win .num', fmt(plan.base + s.sum));
        this.text('.why', n === 0 ? holdTriggerText(this.t, s) : holdCounterText(this.t, s, plan));
        // 出新的就補回次數：剩餘次數那一行從薄荷綠退回，看得出補滿的動作（§12.5）；減少動態時只換字。
        // 用「這一轉有新鎖住的格子」判斷，不比剩餘次數：第一轉就出新的時次數是 3 → 3，數字沒變也要標。
        if (n > 0 && s.fresh.length > 0) this.refill();
      },
      done: () => {
        this.holding = null;
        this.skipButton.hidden = true;
        this.lock(AFTER_HOLD_MS);
        this.act.landed();
      },
    });
    if (this.state !== null) this.renderStatus(this.state);
  }

  private refill(): void {
    if (this.still.matches) return;
    const why = must(this.root, '.why');
    // 只給起點：從主題的薄荷綠光退回原本的字色。顏色先讀出來，不在動畫裡寫 var()。
    const glow = getComputedStyle(why).getPropertyValue('--frame-inner').trim();
    if (glow === '') return;
    why.animate([{ color: glow, textShadow: `0 0 10px ${glow}` }], {
      duration: REFILL_MS,
      easing: 'ease-out',
    });
  }

  /** 主鍵換了意思：一段時間不收輸入，鍵顯示為停用；時間到再畫一次。 */
  private lock(ms: number): void {
    this.lockUntil = performance.now() + ms;
    window.setTimeout(() => {
      if (this.state !== null) this.renderStatus(this.state);
    }, ms);
  }

  private locked(): boolean {
    return performance.now() < this.lockUntil;
  }

  /** 這一局沒有成立：轉輪停回原來的盤面，不當成結果。 */
  private abandon(): void {
    this.reels.cancel();
    this.shown = this.state?.round ?? null;
  }

  /** 補看的局（斷線期間完成）只標出結果，不演慶祝：不跳數字、不亮框，玩家才不會以為剛剛才贏（#85 U3）。 */
  private showResult(r: Round): void {
    this.shown = r;
    const replay = this.state?.replay === true;
    const won = r.totalWin >= r.totalBet;
    const plan = this.plan(r);
    const cheer = won && !replay;
    this.text(
      '.win .lb',
      plan !== null ? holdLabel(plan) : r.totalWin > 0 && !won ? '回收' : '贏分',
    );
    let said = r.totalWin === 0 ? '沒有中獎' : `${won ? '贏' : '回收'} ${r.totalWin}`;
    if (replay) said = replayText(r);
    this.text('.sr', said);
    // 收集與滿盤獎畫在鎖定重轉的格子上；觸發的局連路數贏分也不在轉輪上標（播放層蓋著，框會透出來），寫在面板上。
    this.reels.light(plan === null ? baseWins(this.t, r) : [], r.window);
    if (plan !== null) this.hold?.show(plan);
    this.main.classList.toggle('won', cheer);
    this.main.classList.toggle('big', cheer && r.totalWin >= r.totalBet * BIG_WIN);
    // 鎖定重轉播放時贏分已經一路累計上來，不再從 0 數。
    if (cheer && !this.still.matches && plan === null) this.countUp(r);
    else this.text('.win .num', fmt(r.totalWin));
    if (plan !== null) {
      // 結束的那一行固定：路數與收下分開寫、相加等於贏分，不輪播（輪播到「收下」那一筆時會對不上大字）
      this.text('.why', holdEndText(plan));
      return;
    }
    if (r.wins.length < 2) return;
    let i = 0;
    this.cycle = window.setInterval(() => {
      const w = r.wins[i++ % r.wins.length];
      if (w === undefined) return;
      this.reels.light(isFeatureWin(this.t, w) ? [] : [w], r.window);
      this.text('.why', this.describe(w, r.wins));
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
    const holding = this.holding !== null;
    const reconnect = canReconnect(s);
    let label = '旋轉';
    if (holding) label = '快停';
    else if (restart) label = '重新開始';
    else if (reconnect) label = '重新連線';
    this.spinButton.textContent = label;
    this.spinButton.setAttribute(
      'aria-disabled',
      String(this.locked() || (!holding && why !== null && !restart && !reconnect)),
    );
    this.skipButton.setAttribute('aria-disabled', String(this.locked()));
    this.main.classList.toggle('rolling', s.phase === 'waiting' || s.phase === 'landing');
    const conn = must(this.root, '.conn');
    conn.textContent = linkText(s);
    conn.dataset['ok'] = String(s.link === 'ok');
    conn.dataset['link'] = s.link;
    if (holding) return; // 播放中的提示由播放自己寫（剩幾次、鎖住幾格）
    const text = this.message(s, why, restart);
    // 上次暫停的局要讓人注意到：換成提醒的樣式，也念給讀屏。
    const alert = s.flagged !== null && (restart || text.startsWith('上一局'));
    must(this.root, '.why').dataset['tone'] = alert ? 'alert' : '';
    this.text('.why', text);
    if (alert && this.announced !== text) this.text('.sr', text);
    this.announced = alert ? text : '';
  }

  private message(s: State, why: ReturnType<typeof blocked>, restart: boolean): string {
    if (restart) return restartText(s);
    const confirming = confirmingText(s);
    if (confirming !== '') return confirming;
    if (s.link === 'offline') return LINK_BLOCKED.offline;
    if (why === 'loading') return s.loginError === '' ? '準備中' : LOGIN_FAILED[s.loginError];
    if (why === 'unstable' || why === 'reconnecting') return LINK_BLOCKED[why];
    if (s.phase === 'landing' && s.replay && s.round !== null) return replayText(s.round);
    if (why === 'busy') return this.still.matches ? '轉動中' : '';
    if (s.notice !== '') return NOTICE[s.notice];
    if (why === 'insufficient') return NOTICE.insufficient;
    if (s.flagged !== null) return flaggedText(s.flagged, s.betUnits);
    const r = s.round;
    if (r === null) return startText(s);
    if (s.replay) return replayText(r);
    const plan = this.plan(r);
    if (plan !== null) {
      // 全滿時滿盤獎另起一行（§12.5）；.why 是 pre-line，換行照樣顯示。
      return holdEndText(plan);
    }
    const first = r.wins[0];
    if (first === undefined) return '沒有中獎';
    if (r.wins.length === 1) return this.describe(first, r.wins);
    return `${r.wins.length} ${this.t.evaluation.kind === 'lines' ? '條線' : '組'}中獎`;
  }

  private renderHalt(s: State): void {
    const d = stopDialog(s);
    this.stop.hidden = d === null;
    this.main.inert = d !== null || !this.sheet.hidden || this.hist.open;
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
    return s.phase === 'idle' && s.link === 'ok' && broke(s);
  }

  private toggleHistory(on: boolean): void {
    this.hist.show(on);
    this.main.inert = on || !this.stop.hidden;
    must(on ? this.hist.el : this.root, on ? '.close' : '.rec').focus({ preventScroll: true });
  }

  private toggleHelp(on: boolean): void {
    if (on) must(this.sheet, '.cols').innerHTML = this.help();
    this.sheet.hidden = !on;
    this.main.inert = on;
    must(on ? this.sheet : this.root, on ? 'button' : '.help').focus({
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
          `<tr><td>${symbolImg(this.t.id, x.id)}${x.name}</td>${x.pays.map((v) => `<td>${v === 0 ? '—' : fmt(v * lb)}</td>`).join('')}</tr>`,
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
    // 進場前還沒有押注單位：用款式自己的（路數是 units，線數是線的條數），滿盤獎的積分才不會寫成 0
    const f = this.t.feature;
    const hold =
      f === undefined
        ? ''
        : holdHelpHtml(
            this.t,
            f,
            lb,
            units > 0 ? units : ev.kind === 'ways' ? ev.units : ev.lines.length,
          );
    return `<table><thead><tr><th>中獎積分（線注 ${lb}${per}）</th><th>3 連</th><th>4 連</th><th>5 連</th></tr></thead><tbody>${rows}</tbody></table><div><p>${this.t.rules}</p><p>${range}${rtp === '' ? '' : `理論回報率 ${rtp}，是長期平均，每種線注都一樣。`}</p>${lines}</div>${hold}`;
  }

  private describe(w: Win, all: readonly Win[]): string {
    return winText(this.t, w, all);
  }

  private text(sel: string, t: string): void {
    const e = must(this.root, sel);
    if (e.textContent !== t) e.textContent = t;
  }
}

/** 判獎的贏分；收集與滿盤獎不在轉輪上標格子。路數的贏分線號也是 0，所以用符號分（isFeatureWin）。 */
function baseWins(t: TitleView, r: Round): readonly Win[] {
  return r.wins.filter((w) => !isFeatureWin(t, w));
}

function span(t: string): HTMLSpanElement {
  const e = document.createElement('span');
  e.textContent = t;
  return e;
}
