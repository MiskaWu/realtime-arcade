// HUD（art-direction §4）：倒數、承諾、連線、行情、新聞、籌碼與分數、庫存、押注。
// app 持有一份 HudModel 原地更新，每幀交給 update()；欄位沒變就不碰 DOM。
import { formatCountdown, formatInt, formatPrice, startCountdownDigit } from '../shared/format';
import {
  BETS,
  KINDS,
  MARKET_RAMP_TICKS,
  NUM_KINDS,
  NewsKind,
  PRICE_ONE,
  Phase,
  ROUND_TICKS,
} from '../shared/rules';
import type { NewsInfo } from '../state/mirror';
import { betLook } from './bet-look';
import { NumberSlot, TextSlot, el, replayAnimation, setClass } from './dom';
import { NOTICE, NOTICE_FULL, NOTICE_PILL } from './notice';

export interface HudModel {
  renderTick: number;
  phase: number;
  /** renderTick 當下的籌碼（派彩、退還等畫面演到才算；自己的開火立刻扣）。 */
  shownChips: number;
  /** 能花的籌碼（權威 − 未確認押注）：押注鈕能不能按看這個，和本地預檢一致。 */
  spendableChips: number;
  /** renderTick 當下的分數。 */
  score: number;
  /** 長度 5，renderTick 當下的單位數。 */
  readonly inventory: number[];
  /** 長度 5，renderTick 當下的行情。 */
  readonly prices: number[];
  /** 長度 5，約 1 秒前的行情（決定 ▲▼）。 */
  readonly pricesBefore: number[];
  bet: number;
  rttMs: number;
  desync: number;
  news: NewsInfo | null;
  /** 連線狀態提示；空字串表示不顯示。 */
  status: string;
  /** 開局倒數（COUNTDOWN）還剩幾毫秒；不在倒數時是 -1。 */
  countdownLeftMs: number;
}

export function newHudModel(): HudModel {
  return {
    renderTick: 0,
    phase: Phase.Unspecified,
    shownChips: 0,
    spendableChips: 0,
    score: 0,
    inventory: [0, 0, 0, 0, 0],
    prices: [PRICE_ONE, PRICE_ONE, PRICE_ONE, PRICE_ONE, PRICE_ONE],
    pricesBefore: [PRICE_ONE, PRICE_ONE, PRICE_ONE, PRICE_ONE, PRICE_ONE],
    bet: 1,
    rttMs: 0,
    desync: 0,
    news: null,
    status: '',
    countdownLeftMs: -1,
  };
}

export interface HudHandlers {
  onBet(bet: number): void;
}

const PHASE_LABEL: Readonly<Record<number, string>> = {
  [Phase.Waiting]: '等待玩家',
  [Phase.Countdown]: '即將開始',
  [Phase.Playing]: '',
  [Phase.Boss]: 'Boss 時段',
  [Phase.Settling]: '結算中',
};

function newsText(n: NewsInfo): string {
  const name = KINDS[n.kind - 1]?.name ?? '零件';
  const pct = String(Math.round(n.magnitude / 100));
  return n.news === NewsKind.ProductionCut
    ? `原廠減產！${name} +${pct}%`
    : `砍單！${name} −${pct}%`;
}

interface MarketCell {
  readonly root: HTMLElement;
  readonly price: NumberSlot;
  readonly arrow: TextSlot;
  dir: number;
}

interface InvCell {
  readonly root: HTMLElement;
  readonly units: NumberSlot;
  readonly value: NumberSlot;
}

export class Hud {
  readonly root: HTMLElement;
  private readonly countdown: TextSlot;
  private readonly start: HTMLElement;
  private readonly startDigit: TextSlot;
  private readonly startLock: TextSlot;
  private readonly phaseLabel: TextSlot;
  private readonly commitBtn: HTMLButtonElement;
  private readonly commitFull: HTMLElement;
  private readonly ping: NumberSlot;
  private readonly debug: HTMLElement;
  private readonly debugText: NumberSlot;
  private readonly status: TextSlot;
  private readonly market: MarketCell[] = [];
  private readonly news: HTMLElement;
  private readonly newsText: TextSlot;
  private readonly chips: NumberSlot;
  private readonly score: NumberSlot;
  private readonly inv: InvCell[] = [];
  private readonly bets: HTMLElement;
  private readonly betButtons: HTMLButtonElement[] = [];
  private lastBet = -1;
  private lastSecond = -1;
  private lastPhase = -1;
  private shownNews: NewsInfo | null = null;
  private hotKind = -1;

  constructor(parent: HTMLElement, handlers: HudHandlers, showDebug: boolean) {
    const root = el('div', 'hud');
    root.dataset['testid'] = 'hud';
    this.root = root;

    const top = el('div', 'hud-top');
    const cd = el('div', 'countdown');
    cd.dataset['testid'] = 'countdown';
    this.countdown = new TextSlot(cd);
    const pl = el('div', 'phase-label');
    pl.dataset['testid'] = 'phase';
    this.phaseLabel = new TextSlot(pl);
    top.append(cd, pl);

    // 開局倒數（版面稿 §5.2）：中央圓形底板上「開局倒數」與大字 3、2、1，下方一行承諾；局時倒數這時收起
    this.start = el('div', 'start-countdown');
    this.start.dataset['testid'] = 'start-countdown';
    this.start.hidden = true;
    const startDigit = el('b');
    this.startDigit = new TextSlot(startDigit);
    const startLock = el('div', 'start-lock');
    this.startLock = new TextSlot(startLock);
    this.start.append(el('div', 'start-label', '開局倒數'), startDigit, startLock);

    // 純積分聲明（screens-and-states.md §4 的 pill 外觀）：左上角回大廳膠囊下方；點開展開完整句，收合時讀屏讀短句
    const notice = el('button', 'notice-pill', NOTICE_PILL);
    notice.type = 'button';
    notice.dataset['testid'] = 'points-only-notice';
    notice.setAttribute('aria-label', NOTICE);
    notice.setAttribute('aria-expanded', 'false');
    notice.addEventListener('click', () => {
      const open = notice.getAttribute('aria-expanded') !== 'true';
      notice.setAttribute('aria-expanded', String(open));
      notice.textContent = open ? NOTICE_FULL : NOTICE_PILL;
      if (open) notice.removeAttribute('aria-label');
      else notice.setAttribute('aria-label', NOTICE);
    });

    const corner = el('div', 'hud-corner');
    this.commitBtn = el('button', 'commit', '承諾 --------');
    this.commitBtn.type = 'button';
    this.commitBtn.setAttribute('aria-expanded', 'false');
    this.commitFull = el('div', 'commit-full');
    this.commitFull.hidden = true;
    this.commitBtn.addEventListener('click', () => {
      const open = this.commitFull.hidden;
      this.commitFull.hidden = !open;
      this.commitBtn.setAttribute('aria-expanded', String(open));
    });
    const net = el('div', 'net');
    const pingSpan = el('span');
    this.ping = new NumberSlot(pingSpan, (n) => `延遲 ${String(Math.round(n))} ms`);
    net.append(pingSpan);
    corner.append(this.commitBtn, this.commitFull, net);

    this.debug = el('div', 'debug');
    this.debug.dataset['testid'] = 'desync';
    this.debugText = new NumberSlot(this.debug, (n) => `去同步 ${String(n)}`);
    this.debug.hidden = !showDebug;

    const st = el('div', 'status-banner');
    st.setAttribute('role', 'status');
    this.status = new TextSlot(st);
    st.hidden = true;

    const market = el('div', 'market');
    market.setAttribute('aria-label', '行情');
    for (let k = 0; k < NUM_KINDS; k++) {
      const cell = el('span', 'cell');
      cell.dataset['kind'] = String(k + 1);
      const name = el('span', '', `${KINDS[k]?.short ?? '?'} `);
      const price = el('span');
      const arrow = el('span');
      cell.append(name, price, arrow);
      market.append(cell);
      this.market.push({
        root: cell,
        price: new NumberSlot(price, formatPrice),
        arrow: new TextSlot(arrow),
        dir: 0,
      });
    }

    this.news = el('div', 'news');
    this.news.setAttribute('role', 'status');
    this.newsText = new TextSlot(this.news);
    this.news.hidden = true;

    const bl = el('div', 'hud-bottom-left');
    const invRow = el('div', 'inventory');
    invRow.setAttribute('aria-label', '庫存');
    for (let k = 0; k < NUM_KINDS; k++) {
      const cell = el('span', 'cell');
      const units = el('b');
      const value = el('span');
      cell.append(`${KINDS[k]?.short ?? '?'} `, units, ' ', value);
      invRow.append(cell);
      this.inv.push({
        root: cell,
        units: new NumberSlot(units, formatInt),
        value: new NumberSlot(value, (n) => `(${formatInt(n)})`),
      });
    }
    const chipsLine = el('div');
    const chips = el('span', 'chips');
    chips.dataset['testid'] = 'chips';
    this.chips = new NumberSlot(chips, formatInt);
    chipsLine.append('籌碼 ', chips);
    const scoreLine = el('div', 'score');
    const score = el('span');
    score.dataset['testid'] = 'score';
    this.score = new NumberSlot(score, formatInt);
    scoreLine.append('分數 ', score);
    bl.append(invRow, chipsLine, scoreLine);

    this.bets = el('div', 'bets');
    this.bets.setAttribute('role', 'group');
    this.bets.setAttribute('aria-label', '押注');
    BETS.forEach((b, i) => {
      const btn = el('button', '', String(b));
      btn.type = 'button';
      btn.dataset['bet'] = String(b);
      btn.title = `押注 ${String(b)}（鍵盤 ${String(i + 1)}）`;
      const choose = (): void => {
        if (!btn.disabled) handlers.onBet(b);
      };
      // 按下就選：第一指按著場地連射時，瀏覽器不會替第二指合成 click。click 留給鍵盤。
      btn.addEventListener('pointerdown', choose);
      btn.addEventListener('click', choose);
      this.betButtons.push(btn);
      this.bets.append(btn);
    });

    root.append(top, this.start, notice, corner, this.debug, st, market, this.news, bl, this.bets);
    root.hidden = true;
    parent.append(root);
  }

  show(): void {
    this.root.hidden = false;
  }

  hide(): void {
    this.root.hidden = true;
  }

  setCommit(hex: string): void {
    this.commitBtn.textContent = `承諾 ${hex.slice(0, 8)}`;
    this.startLock.set(`這一局的隨機結果已經鎖定：承諾 ${hex.slice(0, 8)}`);
    this.commitFull.textContent = '';
    this.commitFull.append(
      `sha256(seed) = ${hex}`,
      el('br'),
      '這一局的隨機結果在開局前就已鎖定；局終公開種子後，你可以按「我要驗牌」自己重算一遍。',
    );
  }

  /** 被拒：押注按鈕抖一下（art-direction §6）。 */
  shakeBets(): void {
    replayAnimation(this.bets, 'shake');
  }

  update(m: HudModel): void {
    // 倒數與階段
    if (m.phase !== this.lastPhase) {
      this.lastPhase = m.phase;
      this.phaseLabel.set(PHASE_LABEL[m.phase] ?? '');
      setClass(this.countdown.node, 'boss', m.phase === Phase.Boss);
      setClass(this.countdown.node, 'pulse', m.phase === Phase.Boss);
    }
    const playing = m.phase === Phase.Playing || m.phase === Phase.Boss;
    const left = playing ? Math.max(0, ROUND_TICKS - Math.floor(m.renderTick)) : 0;
    const sec = playing ? Math.ceil(left / 20) : -2;
    if (sec !== this.lastSecond) {
      this.lastSecond = sec;
      this.countdown.set(playing ? formatCountdown(left) : '');
    }
    const counting = m.phase === Phase.Countdown && m.countdownLeftMs >= 0;
    if (this.start.hidden === counting) this.start.hidden = !counting;
    if (counting) this.startDigit.set(String(startCountdownDigit(m.countdownLeftMs)));

    this.ping.set(Math.round(m.rttMs));
    this.debugText.set(m.desync);
    this.status.set(m.status);
    if (this.status.node.hidden !== (m.status === '')) this.status.node.hidden = m.status === '';

    // 新聞：renderTick 越過事件 tick 才顯示，持續爬升期（40 tick = 2 秒）
    const n = m.news;
    const newsOn =
      n !== null && m.renderTick >= n.tick && m.renderTick < n.tick + MARKET_RAMP_TICKS;
    if (newsOn && n !== this.shownNews) {
      this.shownNews = n;
      this.newsText.set(newsText(n));
      setClass(this.news, 'up', n.news === NewsKind.ProductionCut);
      setClass(this.news, 'down', n.news !== NewsKind.ProductionCut);
      replayAnimation(this.news, 'news');
    }
    if (this.news.hidden === newsOn) this.news.hidden = !newsOn;
    const hot = newsOn ? n.kind - 1 : -1;

    // 行情
    for (let k = 0; k < NUM_KINDS; k++) {
      const c = this.market[k];
      if (c === undefined) continue;
      const p = m.prices[k] ?? PRICE_ONE;
      c.price.set(p);
      const before = m.pricesBefore[k] ?? p;
      const dir = p > before ? 1 : p < before ? -1 : 0;
      if (dir !== c.dir) {
        c.dir = dir;
        c.arrow.set(dir > 0 ? '▲' : dir < 0 ? '▼' : '–');
        setClass(c.root, 'up', dir > 0);
        setClass(c.root, 'down', dir < 0);
      }
      if (hot !== this.hotKind) setClass(c.root, 'hot', k === hot);
    }
    this.hotKind = hot;

    // 籌碼、分數、庫存
    this.chips.set(m.shownChips);
    this.score.set(m.score);
    for (let k = 0; k < NUM_KINDS; k++) {
      const c = this.inv[k];
      if (c === undefined) continue;
      const units = m.inventory[k] ?? 0;
      if (c.units.set(units) && units > 0) replayAnimation(c.root, 'bump');
      const mult = KINDS[k]?.multiplier ?? 0;
      c.value.set(Math.trunc((units * mult * (m.prices[k] ?? PRICE_ONE)) / PRICE_ONE));
    }

    // 押注
    for (let i = 0; i < this.betButtons.length; i++) {
      const b = this.betButtons[i];
      if (b === undefined) continue;
      const look = betLook(m.phase, m.spendableChips, BETS[i] ?? 0);
      if (b.dataset['look'] === look) continue;
      b.dataset['look'] = look;
      b.disabled = look === 'off';
    }
    if (m.bet !== this.lastBet) {
      this.lastBet = m.bet;
      for (const b of this.betButtons) {
        b.setAttribute('aria-pressed', String(b.dataset['bet'] === String(m.bet)));
      }
    }
  }

  /** 新的一局：清掉快取，下次 update 全部重寫。 */
  reset(): void {
    this.lastBet = -1;
    this.lastSecond = -1;
    this.lastPhase = -1;
    this.shownNews = null;
    this.hotKind = -1;
    this.chips.reset();
    this.score.reset();
    for (const c of this.inv) {
      c.units.reset();
      c.value.reset();
    }
    for (const c of this.market) {
      c.price.reset();
      c.dir = 2;
    }
  }
}
