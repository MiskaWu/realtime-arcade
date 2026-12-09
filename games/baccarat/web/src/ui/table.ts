// 牌桌畫面（設計稿 B「左右對決」）：建一次 DOM，之後只照 View 更新。玩家操作以 Intent 交給 app。
import { fmt } from '../shared/format';
import type { Area, Side } from '../shared/rules';
import { AREA_NAME, AREAS, CHIPS, rankOf, suitOf } from '../shared/rules';
import type { AreaView, ChipTag, ShownCard, View } from '../state/view';
import { NOTICE } from './notice';

export type Intent =
  | { readonly type: 'place'; readonly area: Area }
  | { readonly type: 'chip'; readonly value: number }
  | { readonly type: 'clear' | 'again' | 'confirm' | 'refill' | 'resume' | 'reload' };

const ODDS: Readonly<Record<Area, string>> = { P: '1 賠 1', B: '1 賠 0.95', T: '1 賠 8' };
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
    <div class="dots" data-h="dots" aria-label="最近的結果"></div>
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

/** 桌機（1280×720）或手機（844×390）的邏輯尺寸，整塊縮放；手機直拿時轉 90 度。 */
const SIZE = { phone: [844, 390], desk: [1280, 720] } as const;
const DESK_MIN_PX = 560;

export class TableUi {
  private readonly stage = document.createElement('div');
  private readonly main: HTMLButtonElement;
  private readonly overAction: HTMLButtonElement;
  private mainAction: View['main']['action'] = null;
  private overKind: 'resume' | 'reload' | null = null;

  constructor(
    private readonly frame: HTMLElement,
    private readonly onIntent: (i: Intent) => void,
  ) {
    frame.classList.add('frame');
    this.stage.className = 'stage';
    this.stage.innerHTML = HTML;
    frame.replaceChildren(this.stage);
    this.main = mustButton(this.stage, '[data-act=main]');
    this.overAction = mustButton(this.stage, '[data-act=over]');
    this.bind();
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
    this.put('balance', v.balance);
    this.put('center', v.center);
    this.put('sub', v.sub);
    this.put('amount', v.amount);
    this.slot('amount').classList.toggle('up', v.up);
    this.put('net', NET_TEXT[v.net]);
    this.put('toast', v.toast);
    for (const area of AREAS) this.renderArea(area, v.areas[area], v.canBet);
    for (const side of SIDES) this.renderHand(side, v);
    this.renderHistory(v.history);
    this.renderControls(v);
    this.renderOverlay(v.overlay);
  }

  private renderArea(area: Area, a: AreaView, canBet: boolean): void {
    must(this.stage, `[data-look=${area}]`).dataset['mood'] = a.look;
    must(this.stage, `button[data-area=${area}]`).setAttribute('aria-disabled', String(!canBet));
    text(must(this.stage, `[data-tt=${area}]`), a.total);
    const key = a.chips.map((t) => t.kind + t.text).join('|');
    list(must(this.stage, `[data-my=${area}]`), key, () => a.chips.map(tagNode));
  }

  private renderHand(side: Side, v: View): void {
    const cards = v.cards[side];
    text(must(this.stage, `[data-pt=${side}]`), v.points[side]);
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

  private renderHistory(history: readonly Area[]): void {
    const shown = history.slice(this.frame.classList.contains('desk') ? -20 : -14);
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
    const desk = Math.min(w, h) >= DESK_MIN_PX;
    this.frame.classList.toggle('desk', desk);
    const [W, H] = SIZE[desk ? 'desk' : 'phone'];
    const upright = h > w;
    const s = upright ? Math.min(h / W, w / H) : Math.min(w / W, h / H);
    this.stage.style.transform = upright
      ? `translate(${px((w + H * s) / 2)}, ${px((h - W * s) / 2)}) rotate(90deg) scale(${String(s)})`
      : `translate(${px((w - W * s) / 2)}, ${px((h - H * s) / 2)}) scale(${String(s)})`;
  }
}

function px(n: number): string {
  return `${String(n)}px`;
}
