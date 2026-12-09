// 主畫面（設計稿甲「霓虹夜街」）：把狀態畫出來，把玩家的操作交出去。
import { blocked, broke, shownBalance, totalBet } from '../state/game';
import type { HaltReason, Settled, State, Warning } from '../state/game';
import type { Round, Win } from '../shared/domain';
import { LINES, SYMBOLS, symbolName } from '../shared/title';
import { Reels } from './reels';
import { SYMBOL_DEFS, symbolSvg } from './symbols';

export interface Actions {
  spin(): void;
  bet(lineBet: number): void;
  landed(): void;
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

const HALT: Readonly<
  Record<Exclude<HaltReason, 'seed'>, readonly [title: string, body: string, button: string]>
> = {
  replaced: ['已在其他地方開啟', '同一時間只能在一個分頁玩。', '在這裡玩'],
  outdated: ['遊戲更新了', '重新整理就能繼續玩。', '重新整理'],
  reset: ['測試版更新了', '積分已經重設，重新整理就能繼續玩。', '重新整理'],
};

/** 沒有結算的警示才能說沒有扣注；種子期變了或已經結算的，積分以伺服器為準（game-rules §2.3 第 5 點）。 */
const NOT_CHARGED = '下注已暫停，這次沒有扣注。';
const WARNING: Readonly<Record<Exclude<Warning['reason'], 'settled'>, string>> = {
  clientSeed: `已啟用的種子期帶的玩家種子或版本，和這個瀏覽器送出的不一樣。${NOT_CHARGED}`,
  replaced: `版本沒有更新，待啟用的種子卻被換掉了。${NOT_CHARGED}`,
  missing: `伺服器沒有提供可以啟用的種子。${NOT_CHARGED}`,
  rejected: `伺服器以種子為由拒絕了這次請求。${NOT_CHARGED}`,
  epoch: '重新連線後，已啟用的種子期或序號和剛才不一樣。積分以伺服器為準，可能已經變動。',
};

/** 已結算的局哪裡對不上。 */
function mismatchText(f: Settled): string {
  switch (f.why) {
    case 'lineBet':
      return `送出線注 ${fmt(f.sent)}，結果是線注 ${fmt(f.got)}`;
    case 'commit':
      return '結果不屬於目前的種子期';
    case 'totalBet':
      return '總押注不是線注乘以線數';
    case 'clientSeed':
      return '結果用的玩家種子不是你的';
    case 'nonce':
      return '結果的序號沒有接著上一局';
  }
}

function warningText(w: Warning | null): string {
  if (w === null) return '';
  if (w.reason !== 'settled') return WARNING[w.reason];
  return `這一局已經結算，結果卻和你送出的對不上：${mismatchText(w)}。餘額已照伺服器的結果記帳，下注已暫停。`;
}

/** 警示時顯示目前的承諾與玩家種子（§2.3 第 5 點）。 */
function seedInfo(s: State): string {
  if (s.seed !== null) return `承諾 ${s.seed.commit}・玩家種子 ${s.seed.clientSeed}`;
  if (s.record !== null) return `待啟用承諾 ${s.record.commit}・玩家種子 ${s.record.clientSeed}`;
  return '';
}

const NOTICE: Readonly<Record<State['notice'], string>> = {
  '': '',
  unavailable: '維護中，請稍後再試',
  failed: '這一局沒有成立，積分沒有變動',
  conflict: '這個局號已經用過，這次沒有扣注',
  insufficient: '積分不足，請調低線注',
};

const fmt = (n: number): string => n.toLocaleString('en-US');

function must(root: ParentNode, sel: string): HTMLElement {
  const e = root.querySelector<HTMLElement>(sel);
  if (e === null) throw new Error(`找不到 ${sel}`);
  return e;
}

const SHELL = `${SYMBOL_DEFS}<main class="g">
<header class="hd"><h1 class="sign">霓虹果園</h1><p class="pts"><span class="notice" data-testid="points-only-notice"></span><span>測試版，更新時積分會重設</span></p><span class="conn" role="status"></span><button class="tool" type="button">說明</button></header>
<div class="mach"></div>
<div class="box bal"><span class="lb">餘額</span><span class="num" data-testid="balance"></span></div>
<div class="box win"><span class="lb"></span><span class="num" data-testid="win"></span><span class="why"></span></div>
<div class="box bet"><span class="lb"></span><div class="chips" role="group" aria-label="線注"></div></div>
<button class="spin" type="button" data-testid="spin">旋轉</button>
</main>
<section class="sheet" hidden role="dialog" aria-label="說明"><header><h2>說明</h2><span class="notice"></span><button type="button">關閉</button></header><div class="cols"></div></section>
<section class="stop" hidden role="alertdialog"><h2></h2><p></p><p class="sd"></p><p class="pn notice"></p><button type="button"></button></section>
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

  /** notice 是純積分聲明的文字（index.html 的 #points-only），每個畫面都放。 */
  constructor(
    private readonly root: HTMLElement,
    private readonly act: Actions,
    notice: string,
  ) {
    root.innerHTML = SHELL;
    for (const e of root.querySelectorAll('.notice')) e.textContent = notice;
    this.main = must(root, '.g');
    this.spinButton = must(root, '.spin');
    this.sheet = must(root, '.sheet');
    this.stop = must(root, '.stop');
    this.reels = new Reels(() => this.still.matches);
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
    else if (s.round !== null && s.round !== this.shown && !this.reels.rolling)
      this.showResult(s.round);
    else if (before?.phase === 'waiting') this.abandon();
    this.text('.bal .num', fmt(shownBalance(s)));
    this.renderStatus(s);
    this.renderHalt(s);
  }

  private press(): void {
    if (this.state === null) return;
    if (this.canRestart(this.state)) this.act.restart();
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
    if (this.shown !== null || !this.reels.rolling) {
      clearInterval(this.cycle);
      this.shown = null;
      this.landing = '';
      this.main.classList.remove('won', 'big');
      this.text('.win .lb', '贏分');
      this.text('.win .num', '0');
      this.reels.roll();
    }
    const round = s.round;
    if (s.phase === 'landing' && round !== null && this.landing !== round.roundId) {
      this.landing = round.roundId;
      this.reels.land(round, () => {
        this.act.landed();
      });
    }
  }

  /** 這一局沒有成立：轉輪停回原來的盤面，不當成結果。 */
  private abandon(): void {
    this.reels.cancel();
    this.shown = this.state?.round ?? null;
  }

  private showResult(r: Round): void {
    this.shown = r;
    const won = r.totalWin >= r.totalBet;
    this.text('.win .lb', r.totalWin > 0 && !won ? '回收' : '贏分');
    this.text('.sr', r.totalWin === 0 ? '沒有中獎' : `${won ? '贏' : '回收'} ${r.totalWin}`);
    this.reels.light(r.wins);
    this.main.classList.toggle('won', won);
    this.main.classList.toggle('big', r.totalWin >= r.totalBet * BIG_WIN);
    if (won && !this.still.matches) this.countUp(r);
    else this.text('.win .num', fmt(r.totalWin));
    if (r.wins.length < 2) return;
    let i = 0;
    this.cycle = window.setInterval(() => {
      const w = r.wins[i++ % r.wins.length];
      if (w === undefined) return;
      this.reels.light([w]);
      this.text('.why', describe(w));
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
    this.spinButton.textContent = restart ? '重新開始' : '旋轉';
    this.spinButton.setAttribute('aria-disabled', String(why !== null && !restart));
    this.main.classList.toggle('rolling', s.phase === 'waiting' || s.phase === 'landing');
    const conn = must(this.root, '.conn');
    conn.textContent = s.online ? '連線正常' : s.phase === 'loading' ? '連線中' : '重新連線中';
    conn.dataset['ok'] = String(s.online);
    this.text('.why', this.message(s, why, restart));
  }

  private message(s: State, why: ReturnType<typeof blocked>, restart: boolean): string {
    if (restart) return '積分用完了，可以領新的 5,000';
    if (s.phase === 'waiting' && s.tries >= CONFIRMING_TRIES) {
      return '正在確認這一局，不會重複扣分';
    }
    if (why === 'loading') return '準備中';
    if (why === 'offline') return '重新連線中';
    if (why === 'busy') return this.still.matches ? '轉動中' : '';
    if (s.notice !== '') return NOTICE[s.notice];
    if (why === 'insufficient') return NOTICE.insufficient;
    if (s.flagged !== null) {
      return `上次暫停的局 ${s.flagged.roundId.slice(0, 8)} 已照伺服器的結果記帳：${mismatchText(s.flagged)}`;
    }
    const r = s.round;
    if (r === null) return '按旋轉開始';
    const first = r.wins[0];
    if (first === undefined) return '沒有中獎';
    return r.wins.length > 1 ? `${r.wins.length} 條線中獎` : describe(first);
  }

  private renderHalt(s: State): void {
    this.stop.hidden = s.halt === null;
    this.main.inert = s.halt !== null || !this.sheet.hidden;
    if (s.halt === null) return;
    const [title, body, button] =
      s.halt === 'seed' ? ['種子核對失敗', warningText(s.warning), '重新整理'] : HALT[s.halt];
    must(this.stop, 'h2').textContent = title;
    must(this.stop, 'p').textContent = body;
    const info = s.halt === 'seed' ? seedInfo(s) : '';
    must(this.stop, '.sd').textContent = info;
    must(this.stop, '.sd').hidden = info === '';
    must(this.stop, 'button').textContent = button;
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
    const units = s?.betUnits ?? LINES.length;
    const bets = s?.lineBets ?? [];
    const [a, b] = (s?.rtp ?? '').split('/').map(Number);
    const rtp = a !== undefined && b !== undefined ? `${((a / b) * 100).toFixed(2)}%` : '';
    const rows = SYMBOLS.map(
      (x) =>
        `<tr><td>${symbolSvg(x.id)}${x.name}</td>${x.pays.map((v) => `<td>${fmt(v * lb)}</td>`).join('')}</tr>`,
    ).join('');
    const lines = LINES.map(
      (l, n) =>
        `<div><svg viewBox="0 0 100 60"><polyline points="${l.map((r, i) => `${i * 20 + 10},${r * 20 + 10}`).join(' ')}"/></svg>${n + 1}</div>`,
    ).join('');
    const range =
      bets.length === 0
        ? ''
        : `每局總押注最少 ${fmt(Math.min(...bets) * units)}、最多 ${fmt(Math.max(...bets) * units)}。`;
    return `<table><thead><tr><th>中獎積分（線注 ${lb}）</th><th>3 連</th><th>4 連</th><th>5 連</th></tr></thead><tbody>${rows}</tbody></table><div><p>從最左邊起，同一條線上連續 3 個以上相同就中獎。百搭星可以代替任何符號。10 條線都算，每條線只付最高的一組。</p><p>${range}${rtp === '' ? '' : `理論回報率 ${rtp}，是長期平均，每種線注都一樣。`}</p><div class="lines">${lines}</div></div>`;
  }

  private text(sel: string, t: string): void {
    const e = must(this.root, sel);
    if (e.textContent !== t) e.textContent = t;
  }
}

function span(t: string): HTMLSpanElement {
  const e = document.createElement('span');
  e.textContent = t;
  return e;
}

const describe = (w: Win): string =>
  `第 ${w.line} 線・${symbolName(w.symbol)} ${w.count} 連・${fmt(w.amount)}`;
