// 紀錄頁（game-rules §9、企劃書第 6 節）：換種子區、最近的局、一局的重現與驗算面板。
// 列表與詳細頁在同一張頁面上切換，各種畫面尺寸都一樣。伺服器來的文字一律放 textContent；
// 盤面的符號 id 已經在 net/codec 檢查過是這一款的符號，才交給 symbolImg。
import type { Feature, HistoryEntry, Round, TitleView } from '../shared/domain';
import { isFeatureWin } from '../shared/respin';
import { knownSeeds } from '../state/game';
import type { State } from '../state/game';
import { verifiable, verify } from '../state/verify';
import type { Verdict } from '../state/verify';
import {
  FOREIGN,
  RESEED_HELP,
  STEP,
  NO_REPLAY,
  UNREVEALED,
  cascadeRows,
  customSeedHint,
  diffText,
  listHead,
  reseedBlocked,
  respinRows,
  rowStatus,
  rowText,
  timeText,
  verdictText,
  versionText,
  winFacts,
} from './historyCopy';
import { hiveFacts } from './hiveCopy';
import { creditBoard } from './holdHelp';
import { lit } from './lit';
import { symbolImg } from './symbols';

/** 紀錄頁的資料：App 送出 History、收到 HistoryPage 或等太久時更新。 */
export interface HistoryData {
  readonly status: 'loading' | 'ready' | 'error';
  readonly entries: readonly HistoryEntry[];
  /** 這一頁要求的筆數（§16 上限 50）；驗算第 5 步用它判斷更早的局是不是超出紀錄頁。 */
  readonly limit: number;
}

export interface HistoryActions {
  load(): void;
  /** custom 是輸入欄填的玩家種子（已去掉前後空白），沒填是空字串。 */
  reseed(custom: string): void;
}

const fmt = (n: number): string => n.toLocaleString('en-US');

export const HISTORY_SHELL = `<section class="sheet hist" hidden role="dialog" aria-labelledby="hist-title"><header><h2 id="hist-title">紀錄</h2><span class="notice"></span><button type="button" class="close">關閉</button></header>
<div class="hb">
<div class="hl">
<section class="seedbox" aria-labelledby="seed-title"><h3 id="seed-title">種子</h3><dl class="sd now"></dl><p class="foreign" hidden></p><dl class="sd old" hidden></dl><p class="rh"></p><div class="cs"><label for="cs-in">下一期的玩家種子</label><input id="cs-in" class="csin" type="text" autocomplete="off" autocapitalize="off" spellcheck="false" enterkeyhint="go" placeholder="留空就隨機產生" aria-describedby="cs-hint" aria-invalid="false"><p class="csh" id="cs-hint" aria-live="polite"></p></div><div class="act"><span class="rw"></span><button type="button" class="reseed">換種子</button></div></section>
<p class="head"></p><p class="state" role="status"></p><button type="button" class="retry" hidden>重新載入</button>
<ol class="rounds"></ol>
</div>
<div class="hdt" hidden>
<button type="button" class="back">回到紀錄</button>
<h3 class="dt"></h3><p class="past">這是過去的局的重現，不是現在的盤面。</p>
<div class="board" role="img"></div>
<section class="rsp" hidden aria-labelledby="rsp-title"><h4 id="rsp-title">鎖定重轉</h4><ol></ol></section>
<dl class="facts"></dl>
<dl class="sd seeds"></dl>
<section class="verify" aria-labelledby="verify-title"><h3 id="verify-title">驗算</h3><p class="vh"></p><div class="act"><button type="button" class="run">驗算這一局</button></div><p class="verdict" role="status"></p><ol class="steps"></ol></section>
</div>
</div>
</section>`;

function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  text = '',
  cls = '',
): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (text !== '') e.textContent = text;
  if (cls !== '') e.className = cls;
  return e;
}

function must(root: ParentNode, sel: string): HTMLElement {
  const e = root.querySelector<HTMLElement>(sel);
  if (e === null) throw new Error(`找不到 ${sel}`);
  return e;
}

/** 一組標籤與值；值可以選取複製。 */
function pairs(dl: HTMLElement, rows: readonly (readonly [string, string])[]): void {
  dl.replaceChildren(...rows.flatMap(([k, v]) => [el('dt', k), el('dd', v)]));
  dl.hidden = rows.length === 0;
}

export class HistorySheet {
  readonly el: HTMLElement;
  private data: HistoryData = { status: 'loading', entries: [], limit: 0 };
  private selected = '';
  private verdict: Verdict | null = null;
  private state: State | null = null;

  constructor(
    root: ParentNode,
    private readonly t: TitleView,
    private readonly act: HistoryActions,
    onClose: () => void,
  ) {
    this.el = must(root, '.hist');
    must(this.el, '.rh').textContent = RESEED_HELP;
    must(this.el, '.close').addEventListener('click', onClose);
    must(this.el, '.reseed').addEventListener('click', () => {
      this.reseed();
    });
    const input = this.input();
    input.addEventListener('input', () => {
      if (this.state !== null) this.renderSeeds(this.state);
    });
    input.addEventListener('keydown', (e) => {
      // 輸入法選字時按的 Enter 是確認選字，不是送出
      if (e.key === 'Enter' && !e.isComposing) this.reseed();
    });
    must(this.el, '.retry').addEventListener('click', () => {
      act.load();
    });
    must(this.el, '.back').addEventListener('click', () => {
      this.select('');
    });
    must(this.el, '.run').addEventListener('click', () => {
      this.run();
    });
  }

  private input(): HTMLInputElement {
    const e = this.el.querySelector<HTMLInputElement>('.csin');
    if (e === null) throw new Error('找不到 .csin');
    return e;
  }

  /** 輸入欄填的玩家種子，去掉前後空白（貼上時常多帶空白或換行）。 */
  private custom(): string {
    return this.input().value.trim();
  }

  /** 換種子：鍵能按時才送出（和狀態機同一個判斷），送出後清空輸入欄，下一次預設又是隨機產生。 */
  private reseed(): void {
    const custom = this.custom();
    if (this.state === null || reseedBlocked(this.state, custom) !== '') return;
    this.act.reseed(custom);
    this.input().value = '';
    this.renderSeeds(this.state);
  }

  get open(): boolean {
    return !this.el.hidden;
  }

  show(on: boolean): void {
    this.el.hidden = !on;
    if (!on) return;
    this.select('');
    this.act.load();
  }

  /** 局的狀態變了：換種子區跟著更新；換種子完成時重新讀紀錄，剛公開的一期就能驗算。 */
  renderState(s: State, before: State | null): void {
    this.state = s;
    if (!this.open) return;
    this.renderSeeds(s);
    if (before?.phase === 'seeding' && s.phase === 'idle') this.act.load();
  }

  renderData(d: HistoryData): void {
    this.data = d;
    if (!this.open) return;
    // 重新讀到的紀錄可能剛公開了伺服器種子：先前的驗算結果不再算數。
    this.verdict = null;
    this.renderList();
    if (this.selected !== '') this.renderDetail();
  }

  private renderSeeds(s: State): void {
    const now: [string, string][] = [];
    if (s.seed !== null) {
      now.push(
        ['這一期的承諾', s.seed.commit],
        ['這一期的玩家種子', s.seed.clientSeed],
        ['這一期已經玩了', `${fmt(s.seed.nextNonce)} 局`],
      );
    }
    if (s.pending !== null) now.push(['下一期的承諾', s.pending.commit]);
    pairs(must(this.el, '.now'), now);
    const foreign = must(this.el, '.foreign');
    foreign.hidden = !s.foreign;
    foreign.textContent = FOREIGN;
    pairs(
      must(this.el, '.old'),
      s.revealed === null
        ? []
        : [
            ['上一期的承諾', s.revealed.commit],
            ['上一期公開的伺服器種子', s.revealed.serverSeed],
          ],
    );
    const custom = this.custom();
    const hint = customSeedHint(s, custom);
    const csh = must(this.el, '.csh');
    csh.textContent = hint.text;
    csh.setAttribute('data-tone', hint.tone);
    this.input().setAttribute('aria-invalid', String(hint.tone === 'error'));
    const why = reseedBlocked(s, custom);
    must(this.el, '.rw').textContent = why;
    must(this.el, '.reseed').setAttribute('aria-disabled', String(why !== ''));
  }

  private renderList(): void {
    const d = this.data;
    const state = must(this.el, '.state');
    const list = must(this.el, '.rounds');
    must(this.el, '.retry').hidden = d.status !== 'error';
    must(this.el, '.head').textContent =
      d.status === 'ready' && d.entries.length > 0 ? listHead(d.entries.length, d.limit) : '';
    if (d.status === 'loading') state.textContent = '讀取紀錄中';
    else if (d.status === 'error') state.textContent = '讀不到紀錄，請確認連線後重新載入。';
    else if (d.entries.length === 0) state.textContent = '還沒有玩過的局。';
    else state.textContent = '';
    state.hidden = state.textContent === '';
    list.replaceChildren(
      ...(d.status === 'ready' ? d.entries : []).map((e) => {
        const b = el('button');
        b.type = 'button';
        const [time, bet, win] = rowText(e);
        b.append(
          el('span', time, 'tm'),
          el('span', bet),
          el('span', win, e.round.totalWin > 0 ? 'w' : ''),
          el('span', `序號 ${fmt(e.round.nonce)}`, 'nc'),
          el(
            'span',
            rowStatus(this.t, e),
            e.serverSeed !== '' && verifiable(this.t) ? 'st ok' : 'st',
          ),
        );
        b.addEventListener('click', () => {
          this.select(e.round.roundId);
        });
        const li = el('li');
        li.append(b);
        return li;
      }),
    );
  }

  private select(roundId: string): void {
    this.selected = roundId;
    this.verdict = null;
    const detail = roundId !== '' && this.entry() !== undefined;
    must(this.el, '.hl').hidden = detail;
    must(this.el, '.hdt').hidden = !detail;
    if (detail) {
      this.renderDetail();
      must(this.el, '.back').focus({ preventScroll: true });
    } else {
      this.renderList();
      if (this.state !== null) this.renderSeeds(this.state);
    }
  }

  private entry(): HistoryEntry | undefined {
    return this.data.entries.find((e) => e.round.roundId === this.selected);
  }

  private renderDetail(): void {
    const e = this.entry();
    if (e === undefined) {
      this.select('');
      return;
    }
    const r = e.round;
    must(this.el, '.dt').textContent = `序號 ${fmt(r.nonce)}・${timeText(r.timeMs)}`;
    this.renderBoard(r);
    this.renderFeature(r);
    pairs(must(this.el, '.facts'), [
      ['款式', `${this.t.name}（轉輪）`],
      ['版本', versionText(this.t, r.versionId)],
      ['線注與總押注', `${fmt(r.lineBet)}／${fmt(r.totalBet)}`],
      ['餘額', `${fmt(r.balanceBefore)} → ${fmt(r.balanceAfter)}`],
      ['總贏分', fmt(r.totalWin)],
      ...winFacts(this.t, r),
      ...hiveFacts(this.t, r),
    ]);
    pairs(must(this.el, '.seeds'), [
      ['承諾', r.commit],
      ['玩家種子', r.clientSeed],
      ['序號', String(r.nonce)],
      ['伺服器種子', e.serverSeed === '' ? '還沒公開' : e.serverSeed],
    ]);
    const can = verifiable(this.t);
    must(this.el, '.vh').textContent = !can ? NO_REPLAY : e.serverSeed === '' ? UNREVEALED : '';
    must(this.el, '.run').hidden = !can || e.serverSeed === '';
    this.renderVerdict();
  }

  /** 基本局之後的追加流程（game-rules §9.2、§9.3），依 kind 查 DETAILS。收集與總贏分在下面的贏分明細。 */
  private renderFeature(r: Round): void {
    const t = this.t;
    const d = t.feature === undefined ? null : DETAILS[t.feature.kind];
    const rows = d === null ? [] : d.rows(t, r);
    const box = must(this.el, '.rsp');
    box.hidden = rows.length === 0;
    must(box, 'h4').textContent = d?.title ?? '';
    const ol = must(box, 'ol');
    ol.style.setProperty('--rows', String(t.rows));
    ol.style.setProperty('--reels', String(t.reels));
    // 文字只來自款式資料與數字，沒有玩家輸入
    ol.innerHTML = rows.map(detailRow).join('');
  }

  private renderBoard(r: Round): void {
    const t = this.t;
    // 鎖定重轉的收集與滿盤獎不標在基本局的盤面上：那是重轉之後的事，下面的明細另外畫
    const base = r.wins.filter((w) => !isFeatureWin(t, w));
    const on = new Set(lit(t, base, r.window).cells.map(([reel, row]) => reel * t.rows + row));
    const board = must(this.el, '.board');
    board.style.setProperty('--reels', String(t.reels));
    board.style.setProperty('--rows', String(t.rows));
    board.setAttribute(
      'aria-label',
      `當時的盤面，${r.wins.length === 0 ? '沒有中獎' : `${r.wins.length} 筆中獎`}`,
    );
    board.innerHTML = r.window
      .map((id, i) => `<span class="c${on.has(i) ? ' on' : ''}">${symbolImg(t.id, id)}</span>`)
      .join('');
  }

  private run(): void {
    const e = this.entry();
    if (e === undefined) return;
    const known = this.state === null ? [] : knownSeeds(this.state);
    this.verdict = verify(this.t, e, this.data.entries, this.data.limit, known);
    this.renderVerdict();
  }

  private renderVerdict(): void {
    const v = this.verdict;
    const out = must(this.el, '.verdict');
    out.textContent = v === null ? '' : verdictText(v, this.t);
    out.dataset['ok'] = v === null ? '' : String(v.ok);
    must(this.el, '.steps').replaceChildren(
      ...(v?.steps ?? []).map((s) => {
        const li = el('li', '', s.ok ? 'ok' : 'ng');
        li.append(el('span', s.ok ? '相符' : '不符', 'mk'), el('span', STEP[s.key], 'nm'));
        if (s.note !== '') li.append(el('span', s.note, 'nt'));
        if (s.diffs.length > 0) {
          const dl = el('dl', '', 'df');
          for (const d of s.diffs) {
            const [field, recorded, computed] = diffText(d, this.t);
            dl.append(el('dt', field), el('dd', `紀錄 ${recorded}`), el('dd', `重算 ${computed}`));
          }
          li.append(dl);
        }
        return li;
      }),
    );
  }
}

/** 追加流程明細的一列：小盤面與說明（說明的每一段用「・」分開）。 */
interface DetailRow {
  readonly board: string;
  readonly label: string;
  readonly note: string;
}

/**
 * 追加流程在紀錄頁怎麼列，每一種 kind 一列：標題與每一列的小盤面。Feature 多一種沒填這裡，型別檢查就不過
 * （和 ui/feature.ts 的播放註冊表同一個形狀）。
 */
const DETAILS: Readonly<
  Record<
    Feature['kind'],
    {
      readonly title: string;
      readonly rows: (t: TitleView, r: Round) => readonly DetailRow[];
    }
  >
> = {
  // 觸發與每一轉，面額盤面
  'hold-respin': {
    title: '鎖定重轉',
    rows: (t, r) =>
      respinRows(t, r).map((x) => ({
        board: creditBoard(x.credits, x.fresh, `${x.label}：${x.note}`),
        label: x.label,
        note: x.note,
      })),
  },
  // 每一次掉落，符號盤面：中獎的格子框起來、新補入的虛線框
  cascade: {
    title: '連消',
    rows: (t, r) =>
      cascadeRows(t, r).map((x) => ({
        board: symbolBoard(t, x.window, x.won, x.fresh, `${x.label}：${x.note}`),
        label: x.label,
        note: x.note,
      })),
  },
  // 收集條沒有子局：局前、花蜜、局後與付出列在上面的贏分明細（hiveFacts），這一區不出現
  meter: { title: '收集條', rows: () => [] },
};

/** 說明的每一段各自一個 span：窄的時候只在段與段之間換行，「累計」不會被拆成兩行。 */
function detailRow(x: DetailRow): string {
  const note = x.note
    .split('・')
    .map((s) => `<span>${s}</span>`)
    .join('・');
  return `<li>${x.board}<p class="rn"><b>${x.label}</b><span>${note}</span></p></li>`;
}

/** 連消一次掉落之後的盤面（紀錄頁）：中獎的格子框起來，新補入的虛線框。外層要設 --reels、--rows。 */
function symbolBoard(
  t: TitleView,
  window: readonly string[],
  won: readonly number[],
  fresh: readonly number[],
  label: string,
): string {
  const cells = window
    .map((id, i) => {
      const cls = ['c', won.includes(i) ? 'on' : '', fresh.includes(i) ? 'new' : ''].filter(
        (x) => x !== '',
      );
      return `<span class="${cls.join(' ')}">${symbolImg(t.id, id)}</span>`;
    })
    .join('');
  return `<div class="board sb" role="img" aria-label="${label}">${cells}</div>`;
}
