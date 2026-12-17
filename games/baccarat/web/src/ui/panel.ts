// 驗算面板的畫面（設計稿 games/baccarat/docs/design/verify-drafts.html「A＋B 建議的混搭」）：
// 從右邊滑出的一張單子，清單與一局的驗算兩頁。放在不縮放的那一層（跟回大廳的膠囊一樣），字與觸控目標都是真的大小。
// 只照 PanelView 畫；所有文字都走 textContent，局號、種子這些從伺服器來的字串不會被當成 HTML。
import type { Side } from '../shared/rules';
import { rankOf, suitOf } from '../shared/rules';
import type { DetailView, ItemView, PanelAsk, PanelView, RowView } from '../state/panel';
import type { CardCompare, CompareCard, Diff } from '../state/verify';

const SUITS: readonly string[] = ['♠', '♥', '♦', '♣'];
const RANKS: readonly string[] = ['A', '2', '3', '4', '5', '6', '7', '8', '9', '10', 'J', 'Q', 'K'];
/** 接在花色後面，要求用文字樣式畫（不畫成彩色表情符號）。 */
const TEXT_STYLE = '︎';
const SIDE_NAME: Readonly<Record<Side, string>> = { P: '閒', B: '莊' };

type Child = Node | string;

function h(tag: string, cls: string, ...kids: Child[]): HTMLElement {
  const e = document.createElement(tag);
  if (cls !== '') e.className = cls;
  e.append(...kids);
  return e;
}

/** 面板裡的按鈕：data-a 是它做的事，重畫之後用它把焦點放回同一顆。 */
function btn(cls: string, act: string, label: string, onClick: () => void): HTMLButtonElement {
  const b = document.createElement('button');
  b.type = 'button';
  if (cls !== '') b.className = cls;
  b.dataset['a'] = act;
  b.textContent = label;
  b.addEventListener('click', onClick);
  return b;
}

function mini(card: number, differs: boolean): HTMLElement {
  const suit = suitOf(card);
  const red = suit === 1 || suit === 2;
  const e = h(
    'span',
    `cd${red ? ' r' : ''}${differs ? ' dif' : ''}`,
    (RANKS[rankOf(card) - 1] ?? '') + (SUITS[suit] ?? '') + TEXT_STYLE,
  );
  if (differs) e.setAttribute('aria-label', `${e.textContent}（這張不同）`);
  return e;
}

function sideTag(side: Side, text: string, cls: string): HTMLElement {
  return h('span', `${cls} ${side === 'P' ? 'p' : 'b'}`, text);
}

/** 牌面對照的一排：閒的牌、莊的牌，最右邊是這排算出的勝負。 */
function compareRow(
  label: string,
  cards: readonly CompareCard[],
  result: string,
  bad: boolean,
): HTMLElement {
  const group = (side: Side): HTMLElement =>
    h(
      'span',
      'grp',
      sideTag(side, SIDE_NAME[side], 'sl'),
      ...cards.filter((c) => c.side === side).map((c) => mini(c.card, c.differs)),
    );
  return h(
    'div',
    'cr',
    h('span', 'lab', label),
    group('P'),
    group('B'),
    h('span', `res${bad ? ' ng' : ''}`, result),
  );
}

function compareOf(c: CardCompare): HTMLElement {
  return h(
    'div',
    'cmp',
    compareRow('畫面上翻開的', c.shown, c.shownResult, c.shownResult !== c.recalcResult),
    compareRow('用種子重算的', c.recalc, c.recalcResult, false),
  );
}

/** 矮的視窗用的一行版：只列不同的那幾張，畫面上的在前、種子算的在後（放在標題列裡，style.css 決定何時顯示）。 */
function compareLine(c: CardCompare): HTMLElement {
  return h(
    'span',
    'cmp1',
    h('span', 'lab', '畫面'),
    ...c.shown.filter((x) => x.differs).map((x) => mini(x.card, true)),
    h('span', 'lab', '種子'),
    ...c.recalc.filter((x) => x.differs).map((x) => mini(x.card, true)),
  );
}

function diffTable(diffs: readonly Diff[]): HTMLElement {
  const row = (tag: string, cells: readonly string[]): HTMLElement =>
    h('tr', '', ...cells.map((c) => h(tag, '', c)));
  return h(
    'table',
    'df',
    h('thead', '', row('th', ['哪裡', '畫面上的', '用種子算的'])),
    h('tbody', '', ...diffs.map((d) => row('td', [d.where, d.shown, d.recalc]))),
  );
}

function markOf(mark: string, text: string): HTMLElement {
  return h('span', `mk ${mark}`, text);
}

export class VerifyPanel {
  /** 整片的底（點了等於關閉）與右邊的單子。 */
  readonly root = h('div', 'vpanel modal');
  private readonly sheet = h('aside', 'vsheet');
  private key = '';
  private shown = false;
  /** 目前畫的是哪一頁：清單是空字串，一局是它的局號。 */
  private page = '';
  /** 打開面板的那顆按鈕；關閉時焦點回到它。 */
  private opener: HTMLElement | null = null;

  constructor(
    private readonly ask: (a: PanelAsk) => void,
    private readonly run: () => void,
  ) {
    this.root.hidden = true;
    this.root.dataset['testid'] = 'verify-panel';
    this.sheet.setAttribute('role', 'dialog');
    this.sheet.setAttribute('aria-modal', 'true');
    this.sheet.setAttribute('aria-labelledby', 'vs-title');
    this.root.append(this.sheet);
    this.root.addEventListener('click', (e) => {
      if (e.target === this.root) this.ask({ type: 'close' });
    });
    document.addEventListener('keydown', (e) => {
      if (this.root.hidden || e.key !== 'Escape') return;
      e.preventDefault();
      this.ask({ type: 'close' });
    });
  }

  /** 記下是哪顆按鈕打開的（紀錄或路單）。 */
  openedBy(e: HTMLElement): void {
    this.opener = e;
  }

  /** 關閉之後焦點回到打開它的按鈕；牌桌放開之後才呼叫（鎖著的按鈕拿不到焦點）。 */
  focusOpener(): void {
    this.opener?.focus();
  }

  /** 畫面板；回傳開關有沒有變（牌桌要跟著鎖住或放開）。 */
  render(v: PanelView): boolean {
    const toggled = v.open !== this.shown;
    this.shown = v.open;
    this.root.hidden = !v.open;
    if (!v.open) {
      this.key = '';
      return toggled;
    }
    const key = JSON.stringify([v.list, v.detail]);
    if (key === this.key && !toggled) return false;
    this.key = key;
    const focused = document.activeElement;
    const inside = focused instanceof HTMLElement && this.sheet.contains(focused);
    const act = inside ? focused.dataset['a'] : undefined;
    // 同一頁（清單，或同一局）重畫時捲動位置不變：新的一局進清單、驗算結果出來，都不跳回頂端。
    const page = v.detail?.roundId ?? '';
    const top = page === this.page ? (this.sheet.querySelector('.scr')?.scrollTop ?? 0) : 0;
    this.page = page;
    this.sheet.replaceChildren(
      ...(v.detail === null ? this.list(v.list ?? []) : this.detail(v.detail)),
    );
    const scr = this.sheet.querySelector('.scr');
    if (scr !== null) scr.scrollTop = top;
    // 重畫換掉了按鈕：焦點放回做同一件事的那顆；剛打開、焦點原本在面板裡但那顆不見了，放到標題。
    const again =
      act === undefined
        ? undefined
        : [...this.sheet.querySelectorAll<HTMLElement>('[data-a]')].find(
            (e) => e.dataset['a'] === act,
          );
    if (toggled || inside) (again ?? this.title())?.focus({ preventScroll: true });
    return toggled;
  }

  private title(): HTMLElement | null {
    return this.sheet.querySelector<HTMLElement>('#vs-title');
  }

  private head(title: string, back: boolean, past: string): HTMLElement {
    const t = h('h2', '', title);
    t.id = 'vs-title';
    t.tabIndex = -1;
    const kids: Child[] = [];
    if (back)
      kids.push(
        btn('lk', 'back', '‹ 紀錄', () => {
          this.ask({ type: 'back' });
        }),
      );
    kids.push(t);
    if (past !== '') kids.push(h('span', 'past', past));
    kids.push(
      h('span', 'sp'),
      btn('x', 'close', '關閉', () => {
        this.ask({ type: 'close' });
      }),
    );
    return h('div', 'sh', ...kids);
  }

  private list(rows: readonly RowView[]): Node[] {
    const body: Child[] = [h('p', 'note2', '最多留 60 局；重新整理頁面就清空。')];
    if (rows.length === 0) body.push(h('p', 'empty', '還沒有紀錄：進桌之後的每一局都會記在這裡。'));
    else {
      body.push(
        h(
          'ol',
          'rows',
          ...rows.map((r) => {
            const b = btn('', `row:${r.roundId}`, '', () => {
              this.ask({ type: 'pick', roundId: r.roundId });
            });
            b.dataset['round'] = r.roundId;
            b.append(
              h('span', '', r.label),
              h('span', '', r.result),
              h('span', '', r.net),
              h('span', `st2 ${r.tone}`, r.status),
            );
            return h('li', '', b);
          }),
        ),
      );
    }
    return [this.head('最近的局', false, ''), h('div', 'scr', ...body)];
  }

  private detail(d: DetailView): Node[] {
    const body: Child[] = [];
    if (d.hands !== null) {
      const hand = (side: Side): Child[] => [
        sideTag(side, `${SIDE_NAME[side]} ${d.hands?.points[side] ?? ''}`.trim(), 'sdl'),
        ...(d.hands?.cards[side] ?? []).map((c) => mini(c, false)),
      ];
      const note = d.hands.note === '' ? [] : [h('span', 'ann', d.hands.note)];
      body.push(h('div', 'hand', ...hand('P'), ...hand('B'), ...note));
    }
    if (d.voidNote !== null) body.push(h('p', 'ann', d.voidNote));
    if (d.busy) {
      const s = h('p', 'verdict', '驗算中…');
      s.setAttribute('role', 'status');
      body.push(s);
    } else if (d.verdict === null) {
      const go = btn('run', 'run', d.runText, this.run);
      go.disabled = !d.canRun;
      body.push(h('div', 'vrow', go, h('p', 'vh', d.hint)));
    } else {
      const v = h(
        'div',
        `verdict ${d.verdict.mark}`,
        markOf(d.verdict.mark, d.verdict.markText),
        h('span', '', d.verdict.text),
      );
      v.setAttribute('role', 'status');
      v.dataset['testid'] = 'verdict';
      body.push(v, h('ol', 'steps', ...d.items.map((i) => this.item(i))));
    }
    const foot: Child[] = [];
    if (!d.pending) {
      const fold = btn('fold', 'seeds', d.seeds.open ? '收起種子與承諾' : '看種子與承諾', () => {
        this.ask({ type: 'seeds' });
      });
      fold.setAttribute('aria-expanded', String(d.seeds.open));
      foot.push(fold);
    }
    if (d.verdict !== null) foot.push(btn('more', 'run', d.runText, this.run));
    if (foot.length > 0) body.push(h('div', 'vrow foot', ...foot));
    if (d.seeds.open) {
      body.push(
        h(
          'dl',
          'sd',
          ...d.seeds.rows.flatMap((r) => [h('dt', '', r.label), h('dd', 'h', r.value)]),
        ),
      );
    }
    return [this.head(d.label, true, d.past), h('div', 'scr', ...body)];
  }

  /** 一項：標題列（標記、名稱、一句短的）；有算式的整列是展開算式的按鈕。不符時下面列出差在哪。 */
  private item(i: ItemView): HTMLElement {
    const line: Child[] = [markOf(i.mark, i.markText), h('b', '', i.name), h('span', 'br', i.head)];
    if (i.compare !== null) line.push(compareLine(i.compare));
    const calc = i.calc;
    let head: HTMLElement;
    if (calc === null) head = h('div', 'st', ...line);
    else {
      head = btn('st', `calc:${i.key}`, '', () => {
        this.ask({ type: 'calc', key: i.key });
      });
      head.append(...line, h('span', 'go', calc.open ? '收起' : '看怎麼算'));
      head.setAttribute('aria-expanded', String(calc.open));
    }
    const kids: Child[] = [head];
    if (i.mark === 'ng') {
      if (i.compare !== null) kids.push(compareOf(i.compare));
      else if (i.diffs.length > 0) kids.push(diffTable(i.diffs));
    }
    if (calc?.open === true) {
      if (calc.note !== '') kids.push(h('p', 'nt', calc.note));
      kids.push(h('ul', 'dt', ...calc.lines.map((l) => h('li', '', l))));
    }
    const li = h('li', calc?.open === true ? `${i.mark} open` : i.mark, ...kids);
    li.dataset['key'] = i.key;
    return li;
  }
}
