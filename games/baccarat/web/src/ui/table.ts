// 牌桌畫面（設計稿 B「左右對決」，美術方向「深夜絨布」）：建一次 DOM，之後只照 View 更新。玩家操作以 Intent 交給 app。
import { fmt } from '../shared/format';
import type { Area, Side } from '../shared/rules';
import { AREA_NAME, AREAS, CHIPS, oddsText, rankOf, suitOf } from '../shared/rules';
import type { PanelAsk } from '../state/panel';
import type { AreaView, ChipTag, ShownCard, View } from '../state/view';
import { layoutOf } from './layout';
import { LEAVE_DIALOG, LOBBY_LINK, leaveNeedsConfirm } from './lobby';
import { balanceGlows, chipFlies, draftAmount, flyingChip } from './motion';
import { NOTICE } from './notice';
import { VerifyPanel } from './panel';

export type Intent =
  | { readonly type: 'place'; readonly area: Area }
  | { readonly type: 'chip'; readonly value: number }
  | { readonly type: 'clear' | 'again' | 'confirm' | 'refill' | 'resume' | 'reload' | 'verify' }
  | { readonly type: 'panel'; readonly ask: PanelAsk };

const ODDS: Readonly<Record<Area, string>> = {
  P: oddsText('P'),
  B: oddsText('B'),
  T: oddsText('T'),
};
const SUITS: readonly string[] = ['♠', '♥', '♦', '♣'];
const RANKS: readonly string[] = ['A', '2', '3', '4', '5', '6', '7', '8', '9', '10', 'J', 'Q', 'K'];
const SIDES: readonly Side[] = ['P', 'B'];
/** 接在花色後面，要求用文字樣式畫：少了它，手機會把花色畫成彩色表情符號。 */
const TEXT_STYLE = '︎';

function half(side: Side): string {
  return `<div class="half hf${side}" data-look="${side}">
    <button class="area" data-area="${side}" aria-label="押${AREA_NAME[side]}，${ODDS[side]}"></button>
    <div class="in">
      <div class="hd"><span class="an">${AREA_NAME[side]}</span>
        <span class="info"><span>${ODDS[side]}</span><span class="tt" data-tt="${side}"></span></span>
        <b class="pt" data-pt="${side}"></b></div>
      <div class="cards" data-cards="${side}"></div>
      <div class="my" data-my="${side}"></div>
    </div></div>`;
}

const HTML = `
  <div class="top">
    <div class="notice" data-testid="points-only-notice"><span>${NOTICE}</span><span>測試版，更新時積分會重設</span></div>
    <button type="button" class="dots" data-h="dots" aria-label="最近的結果"></button>
    <span class="net" data-h="net"></span>
  </div>
  <div class="duel">
    ${half('P')}
    <div class="core">
      <div class="clock">
        <div class="ringwrap"><svg viewBox="0 0 100 100" aria-hidden="true">
          <circle cx="50" cy="50" r="45"/><circle cx="50" cy="50" r="45" pathLength="100"/>
        </svg><b class="count" data-h="center"></b></div>
        <span class="phase" data-h="sub"></span><span class="amt" data-h="amount"></span>
      </div>
      <button class="area aT" data-area="T" data-look="T" aria-label="押和，${ODDS.T}">
        <span class="an">${AREA_NAME.T}<span class="od">${ODDS.T}</span></span>
        <span class="tt" data-tt="T"></span><span class="my" data-my="T"></span>
      </button>
    </div>
    ${half('B')}
  </div>
  <div class="say"><span class="toast" data-h="toast" role="status"></span></div>
  <div class="bar">
    <div class="bal"><small>積分</small><b data-h="balance"></b></div>
    <div class="chips" role="group" aria-label="選籌碼">${CHIPS.map(
      (v) =>
        `<button class="chip c${String(v)}" data-chip="${String(v)}" aria-label="籌碼 ${String(v)}">${String(v)}</button>`,
    ).join('')}</div>
    <div class="acts">
      <button data-act="clear">清除</button>
      <button data-act="again">押上局</button>
      <button class="ok" data-act="main"></button>
    </div>
  </div>
  <div class="over" data-h="over" hidden><div role="alertdialog" aria-live="polite">
    <b data-h="over-title"></b><p data-h="over-text"></p><button data-act="over" hidden></button>
  </div></div>`;

/** 右上的「紀錄」：和回大廳的膠囊同一層、同樣高，打開驗算面板（設計稿 verify-drafts.html 第二題）。 */
const RECORDS = '<button type="button" class="rec" data-testid="records">紀錄</button>';

const NET_TEXT: Readonly<Record<View['net'], string>> = {
  ok: '連線良好',
  weak: '網路不穩',
  recon: '重連中',
};

function must(root: ParentNode, selector: string): HTMLElement {
  const e = root.querySelector<HTMLElement>(selector);
  if (e === null) throw new Error(`畫面少了 ${selector}`);
  return e;
}

function mustButton(root: ParentNode, selector: string): HTMLButtonElement {
  const e = must(root, selector);
  if (!(e instanceof HTMLButtonElement)) throw new Error(`${selector} 不是按鈕`);
  return e;
}

/** 內容變了才寫入。 */
function text(e: HTMLElement, s: string): void {
  if (e.textContent !== s) e.textContent = s;
}

/** 重畫一串小元素；key 沒變就不動（翻牌動畫才不會重播）。 */
function list(e: HTMLElement, key: string, build: () => Node[]): void {
  if (e.dataset['key'] === key) return;
  e.dataset['key'] = key;
  e.replaceChildren(...build());
}

function cardNode(c: ShownCard): HTMLElement {
  const e = document.createElement('div');
  const suit = suitOf(c.card);
  const red = suit === 1 || suit === 2;
  e.className = `card${red ? ' r' : ''}${c.fresh ? ' new' : ''}`;
  const rank = document.createElement('b');
  rank.textContent = RANKS[rankOf(c.card) - 1] ?? '';
  const mark = document.createElement('i');
  mark.textContent = (SUITS[suit] ?? '') + TEXT_STYLE;
  e.append(rank, mark);
  return e;
}

function tagNode(t: ChipTag): HTMLElement {
  const e = document.createElement('span');
  e.className = t.kind;
  e.textContent = t.text;
  return e;
}

/** 桌機（1280×720）或手機（844×390）的邏輯尺寸，整塊縮放；觸控為主的裝置直拿時轉 90 度（layoutOf）。 */
const SIZE = { phone: [844, 390], desk: [1280, 720] } as const;
/** 頂列原本的高度（舞台座標）；回大廳的膠囊比它高時，頂列跟著加高。 */
const TOP_MIN = { phone: 44, desk: 64 } as const;
/** 膠囊和頂列內容之間留的空隙（螢幕上的 px）。 */
const LOBBY_GAP = 10;
/** 路單的珠（舞台座標）：直徑與間距，和 style.css 的 .dots 一致；最多幾顆。 */
const BEAD = { phone: 26, desk: 32 } as const;
const BEAD_GAP = 4;
const BEADS_MAX = { phone: 14, desk: 20 } as const;
/** 押注時籌碼飛過去的時間（art/styles/baccarat/tokens.json 的 motion.slow）。 */
const FLY_MS = 320;

/** 主要的指標是手指（不是滑鼠或觸控筆）。 */
function touchFirst(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches;
}

/** 玩家要求減少動態時，動效一律不播（CSS 那邊同一條件關掉 animation）。 */
function still(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/**
 * 元素水平中點、由上往下 fy（0 是上緣、1 是下緣）的那一點在舞台座標裡的位置。
 * 舞台整塊縮放與旋轉，offset 系列不受 transform 影響，正好是舞台座標。
 */
function pointIn(stage: HTMLElement, el: HTMLElement, fy: number): { x: number; y: number } {
  let x = el.offsetWidth / 2;
  let y = el.offsetHeight * fy;
  let n: HTMLElement | null = el;
  while (n !== null && n !== stage) {
    x += n.offsetLeft;
    y += n.offsetTop;
    const p: Element | null = n.offsetParent;
    n = p instanceof HTMLElement ? p : null;
  }
  return { x, y };
}

/** 重播一次只播一遍的 CSS 動畫：拿掉 class、強制排版、再加回去。 */
function replay(e: HTMLElement, cls: string): void {
  e.classList.remove(cls);
  e.getBoundingClientRect();
  e.classList.add(cls);
}

export class TableUi {
  private readonly stage = document.createElement('div');
  /** 不縮放的一層，跟舞台同方向（手機直拿時一起轉 90 度）：放回大廳的膠囊與它的對話框，觸控目標才是真的 44px。 */
  private readonly hud = document.createElement('div');
  private readonly link: HTMLAnchorElement;
  private readonly leave: HTMLElement;
  private readonly main: HTMLButtonElement;
  private readonly overAction: HTMLButtonElement;
  /** 頂列右上的「紀錄」（不縮放的那一層）與路單：兩個打開驗算面板的入口。 */
  private readonly rec: HTMLButtonElement;
  private readonly road: HTMLButtonElement;
  /** 頂列（有純積分聲明）：蓋在牌桌上的框從它的下緣開始。 */
  private readonly bar: HTMLElement;
  private readonly panel: VerifyPanel;
  /** 路單打開的局；還沒看過開牌是 null。 */
  private roadRound: string | null = null;
  /** 頂列兩邊讓給膠囊之後，路單放得下幾顆珠（fit 算）。 */
  private beads: number = BEADS_MAX.phone;
  private mainAction: View['main']['action'] = null;
  private overKind: 'resume' | 'reload' | null = null;
  /** 上一次畫的草稿金額；null 是還沒畫過（第一次畫不飛）。動效看的是變化，不是狀態本身。 */
  private readonly drafts: Record<Area, number | null> = { P: null, B: null, T: null };
  private balance = '';
  /** 這時候按回大廳要不要先問（上一次畫的畫面算出來的）。 */
  private leaveAsk = false;

  constructor(
    private readonly frame: HTMLElement,
    private readonly onIntent: (i: Intent) => void,
  ) {
    frame.classList.add('frame');
    this.stage.className = 'stage';
    this.stage.innerHTML = HTML;
    this.hud.className = 'hud';
    this.hud.innerHTML = LOBBY_LINK + LEAVE_DIALOG + RECORDS;
    this.panel = new VerifyPanel(
      (ask) => {
        onIntent({ type: 'panel', ask });
      },
      () => {
        onIntent({ type: 'verify' });
      },
    );
    this.hud.append(this.panel.root);
    frame.replaceChildren(this.stage, this.hud);
    const link = must(this.hud, '[data-testid=lobby-link]');
    if (!(link instanceof HTMLAnchorElement)) throw new Error('回大廳不是連結');
    this.link = link;
    this.leave = must(this.hud, '[data-h=leave]');
    this.main = mustButton(this.stage, '[data-act=main]');
    this.overAction = mustButton(this.stage, '[data-act=over]');
    this.rec = mustButton(this.hud, '[data-testid=records]');
    this.road = mustButton(this.stage, '[data-h=dots]');
    this.bar = must(this.stage, '.top');
    this.bind();
    this.bindLeave();
    new ResizeObserver(() => {
      this.fit();
    }).observe(frame);
    this.fit();
  }

  render(v: View): void {
    const st = this.stage;
    st.dataset['phase'] = v.phase;
    st.dataset['net'] = v.net;
    st.classList.toggle('counting', v.counting);
    st.classList.toggle('last', v.last);
    st.style.setProperty('--p', v.ring.toFixed(3));
    this.renderBalance(v);
    this.put('center', v.center);
    this.put('sub', v.sub);
    this.put('amount', v.amount);
    this.slot('amount').classList.toggle('up', v.up);
    this.put('net', NET_TEXT[v.net]);
    this.put('toast', v.toast);
    for (const area of AREAS) this.renderArea(area, v.areas[area], v);
    for (const side of SIDES) this.renderHand(side, v);
    this.renderHistory(v);
    this.renderControls(v);
    this.renderOverlay(v.overlay);
    this.leaveAsk = leaveNeedsConfirm(v);
    const panelChanged = this.panel.render(v.panel);
    this.relock();
    // 驗算面板關掉時焦點回到打開它的地方：要在 relock() 解鎖之後，鎖住（inert）的元素拿不到焦點。
    if (panelChanged && !v.panel.open) this.panel.focusOpener();
  }

  /** 積分；這局贏了而且積分變了，就閃一下金色。 */
  private renderBalance(v: View): void {
    if (balanceGlows(this.balance, v.balance, v.up)) {
      replay(must(this.stage, '.bal'), 'gain');
    }
    this.balance = v.balance;
    this.put('balance', v.balance);
  }

  private renderArea(area: Area, a: AreaView, v: View): void {
    const look = must(this.stage, `[data-look=${area}]`);
    look.dataset['mood'] = a.look;
    // 籤的張數：和區三張時讓出「全桌」那行，籤才放得下。
    look.dataset['tags'] = String(a.chips.length);
    must(this.stage, `button[data-area=${area}]`).setAttribute('aria-disabled', String(!v.canBet));
    text(must(this.stage, `[data-tt=${area}]`), a.total);
    const key = a.chips.map((t) => t.kind + t.text).join('|');
    const my = must(this.stage, `[data-my=${area}]`);
    list(my, key, () => a.chips.map(tagNode));
    // 還沒確認的注變多了（點了押注區、或押上局）：一枚對應面額的籌碼從籌碼列飛到這一區。
    const before = this.drafts[area];
    const now = draftAmount(a);
    if (before !== null && chipFlies(before, a)) {
      this.fly(flyingChip(now - before, CHIPS), my.querySelector<HTMLElement>('.draft') ?? my);
    }
    this.drafts[area] = now;
  }

  /** 籌碼從籌碼列飛向那張還沒確認的籤，到籤的下緣就淡掉，不蓋住籤上的字。 */
  private fly(chip: number, to: HTMLElement): void {
    const from = this.stage.querySelector<HTMLElement>(`[data-chip="${String(chip)}"]`);
    if (from === null || still()) return;
    const e = document.createElement('i');
    if (typeof e.animate !== 'function') return;
    const a = pointIn(this.stage, from, 0.5);
    const b = pointIn(this.stage, to, 1);
    e.className = `fly c${String(chip)}`;
    e.setAttribute('aria-hidden', 'true');
    e.style.left = px(a.x);
    e.style.top = px(a.y);
    this.stage.append(e);
    const run = e.animate(
      [
        { transform: 'none', opacity: 1 },
        {
          transform: `translate(${px((b.x - a.x) * 0.85)}, ${px((b.y - a.y) * 0.85)}) scale(0.62)`,
          opacity: 0.9,
          offset: 0.8,
        },
        { transform: `translate(${px(b.x - a.x)}, ${px(b.y - a.y)}) scale(0.55)`, opacity: 0 },
      ],
      { duration: FLY_MS, easing: 'cubic-bezier(0.2, 0, 0, 1)' },
    );
    const done = (): void => {
      e.remove();
    };
    run.onfinish = done;
    run.oncancel = done;
  }

  private renderHand(side: Side, v: View): void {
    const cards = v.cards[side];
    const pt = must(this.stage, `[data-pt=${side}]`);
    const moved = pt.textContent !== v.points[side];
    text(pt, v.points[side]);
    // 點數跟著新翻的那張牌變：等牌翻過一半（露出牌面）才出現，不要比牌先洩底。
    if (moved && cards.some((c) => c.fresh) && !still()) replay(pt, 'late');
    const key = cards.map((c) => c.card).join(',');
    list(must(this.stage, `[data-cards=${side}]`), key, () => {
      const nodes: Node[] = cards.map(cardNode);
      while (nodes.length < 2) {
        const empty = document.createElement('div');
        empty.className = 'slot';
        nodes.push(empty);
      }
      return nodes;
    });
  }

  /** 路單：整條是一個按鈕（珠太小，不能一顆一顆按），按了打開剛開完牌的那一局。 */
  private renderHistory(v: View): void {
    const road = v.panel.road;
    this.roadRound = road?.roundId ?? null;
    this.road.disabled = road === null;
    this.road.setAttribute(
      'aria-label',
      road === null ? '最近的結果' : `最近的結果；${road.label}`,
    );
    const shown = this.beads === 0 ? [] : v.history.slice(-this.beads);
    list(this.slot('dots'), shown.join(''), () =>
      shown.map((a) => {
        const e = document.createElement('i');
        e.className = `d${a}`;
        e.textContent = AREA_NAME[a];
        return e;
      }),
    );
  }

  private renderControls(v: View): void {
    CHIPS.forEach((value, i) => {
      const b = mustButton(this.stage, `[data-chip="${String(value)}"]`);
      b.setAttribute('aria-pressed', String(value === v.chip));
      b.disabled = !(v.chipOn[i] ?? false);
    });
    mustButton(this.stage, '[data-act=clear]').disabled = !v.canClear;
    mustButton(this.stage, '[data-act=again]').disabled = !v.canAgain;
    text(this.main, v.main.text);
    this.main.disabled = v.main.action === null;
    this.mainAction = v.main.action;
  }

  private renderOverlay(o: View['overlay']): void {
    this.slot('over').hidden = o === null;
    if (o === null) return;
    this.put('over-title', o.title);
    this.put('over-text', o.text);
    this.overKind = o.action?.kind ?? null;
    this.overAction.hidden = o.action === null;
    text(this.overAction, o.action?.text ?? '');
  }

  private bind(): void {
    for (const area of AREAS) {
      must(this.stage, `button[data-area=${area}]`).addEventListener('click', () => {
        this.onIntent({ type: 'place', area });
      });
    }
    for (const value of CHIPS) {
      const b = must(this.stage, `[data-chip="${String(value)}"]`);
      b.title = fmt(value);
      b.addEventListener('click', () => {
        this.onIntent({ type: 'chip', value });
      });
    }
    for (const type of ['clear', 'again'] as const) {
      must(this.stage, `[data-act=${type}]`).addEventListener('click', () => {
        this.onIntent({ type });
      });
    }
    this.main.addEventListener('click', () => {
      if (this.mainAction !== null) this.onIntent({ type: this.mainAction });
    });
    this.overAction.addEventListener('click', () => {
      if (this.overKind !== null) this.onIntent({ type: this.overKind });
    });
    this.rec.addEventListener('click', () => {
      this.panel.openedBy(this.rec);
      this.onIntent({ type: 'panel', ask: { type: 'open' } });
    });
    this.road.addEventListener('click', () => {
      if (this.roadRound === null) return;
      this.panel.openedBy(this.road);
      this.onIntent({ type: 'panel', ask: { type: 'pick', roundId: this.roadRound } });
    });
  }

  /** 回大廳：這局已下注就先問一次；Esc 與點背景都等於「留在這局」。 */
  private bindLeave(): void {
    this.link.addEventListener('click', (e) => {
      // 另開分頁（⌘／Ctrl／Shift 點、中鍵）照瀏覽器的做法，不攔。
      if (!this.leaveAsk || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey)
        return;
      e.preventDefault();
      this.askLeave(true);
    });
    must(this.leave, '[data-leave=stay]').addEventListener('click', () => {
      this.askLeave(false);
    });
    must(this.leave, '[data-leave=go]').addEventListener('click', () => {
      window.location.assign(this.link.href);
    });
    this.leave.addEventListener('click', (e) => {
      if (e.target === this.leave) this.askLeave(false);
    });
    // 掛在 document：焦點落到頁面上（例如點到對話框的字）時，Esc 與 Tab 一樣要管用；對話框關著時不處理。
    document.addEventListener('keydown', (e) => {
      if (this.leave.hidden) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        this.askLeave(false);
      } else if (e.key === 'Tab') {
        // 焦點只在兩顆按鈕之間輪流，不跑到後面的牌桌。
        e.preventDefault();
        const next = document.activeElement?.getAttribute('data-leave') === 'stay' ? 'go' : 'stay';
        must(this.leave, `[data-leave=${next}]`).focus();
      }
    });
  }

  /**
   * 被蓋住的一律鎖住：不能按、不能聚焦。照現在畫面上開著什麼推出來，不跟著各個開關各自加減（L-820、L-821）；
   * 不列清單，照位置鎖，之後加的元件自動跟著鎖：
   * - 框（離開確認、驗算面板，在頂層）開著：頂層除了這個框都鎖；舞台裡除了頂列整塊鎖；頂列只鎖按鈕與連結。
   * - 遮罩（連線中、重新連線中、牌桌暫停等，在舞台裡）開著：舞台裡除了頂列與遮罩都鎖。頂層與頂列不鎖：
   *   回大廳、紀錄與路單在遮罩之上，連不上時也要能離開、能看紀錄。
   * 聲明不鎖：設 inert 的話聲明雖然看得到，卻不能被讀出（輔助技術略過 inert），也量不到它在最上層（L-819）。
   */
  private relock(): void {
    const modal = [this.leave, this.panel.root].find((m) => !m.hidden) ?? null;
    const mask = this.slot('over');
    const masked = !mask.hidden;
    const lock = (el: Element, on: boolean): void => {
      if (el instanceof HTMLElement && el.inert !== on) el.inert = on;
    };
    for (const el of this.hud.children) lock(el, modal !== null && el !== modal);
    for (const el of this.stage.children) {
      if (el !== this.bar) lock(el, modal !== null || (masked && !el.contains(mask)));
    }
    for (const el of this.bar.querySelectorAll('button, a[href]')) lock(el, modal !== null);
  }

  private askLeave(open: boolean): void {
    this.leave.hidden = !open;
    this.relock();
    (open ? must(this.leave, '[data-leave=stay]') : this.link).focus();
  }

  private slot(name: string): HTMLElement {
    return must(this.stage, `[data-h=${name}]`);
  }

  private put(name: string, s: string): void {
    text(this.slot(name), s);
  }

  private fit(): void {
    const w = this.frame.clientWidth;
    const h = this.frame.clientHeight;
    if (w === 0 || h === 0) return;
    const { desk, upright } = layoutOf(w, h, touchFirst());
    this.frame.classList.toggle('desk', desk);
    const [W, H] = SIZE[desk ? 'desk' : 'phone'];
    const s = upright ? Math.min(h / W, w / H) : Math.min(w / W, h / H);
    this.stage.style.transform = upright
      ? `translate(${px((w + H * s) / 2)}, ${px((h - W * s) / 2)}) rotate(90deg) scale(${String(s)})`
      : `translate(${px((w - W * s) / 2)}, ${px((h - H * s) / 2)}) scale(${String(s)})`;
    // 不縮放的那一層跟舞台同方向；在它的座標裡，舞台左上角在 (left, top)。
    const [lw, lh] = upright ? [h, w] : [w, h];
    this.hud.style.width = px(lw);
    this.hud.style.height = px(lh);
    this.hud.style.transform = upright ? `translate(${px(w)}, 0) rotate(90deg)` : '';
    const left = (lw - W * s) / 2;
    const top = (lh - H * s) / 2;
    // 頂列讓位：左邊留到膠囊右緣再空一格，高度至少到膠囊下緣再空一點（換成舞台座標）。
    const l = this.link;
    const room = (l.offsetLeft + l.offsetWidth + LOBBY_GAP - left) / s;
    const tall = (l.offsetTop + l.offsetHeight + LOBBY_GAP / 2 - top) / s;
    this.stage.style.setProperty('--lobby-w', px(Math.ceil(Math.max(0, room))));
    // 右上的「紀錄」也一樣：頂列右邊讓到它的左緣再空一格。
    const r = this.rec;
    const right = (left + W * s - r.offsetLeft + LOBBY_GAP) / s;
    this.stage.style.setProperty('--rec-w', px(Math.ceil(Math.max(0, right))));
    this.stage.style.setProperty(
      '--top-h',
      px(Math.ceil(Math.max(TOP_MIN[desk ? 'desk' : 'phone'], tall))),
    );
    // 蓋在牌桌上的框（.modal：離開確認、驗算面板）從頂列下緣開始，換成不縮放那一層的座標（L-819）。
    this.hud.style.setProperty('--bar-b', px(top + this.bar.offsetHeight * s));
    // 兩邊讓位之後，路單剩下的寬度放得下幾顆珠（舞台座標；clientWidth 不受縮放影響）。
    const size = desk ? 'desk' : 'phone';
    const fits = Math.floor((this.road.clientWidth + BEAD_GAP) / (BEAD[size] + BEAD_GAP));
    this.beads = Math.max(0, Math.min(BEADS_MAX[size], fits));
  }
}

function px(n: number): string {
  return `${String(n)}px`;
}
