// 紀錄頁（game-rules §9、企劃書第 6 節）：換種子區、最近的局、一局的重現與驗算面板。
// 列表與詳細頁在同一張頁面上切換，各種畫面尺寸都一樣。伺服器來的文字一律放 textContent；
// 盤面的符號 id 已經在 net/codec 檢查過是這一款的符號，才交給 symbolImg。
import type { HistoryEntry, Round, TitleView } from '../shared/domain';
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
  diffText,
  listHead,
  reseedBlocked,
  respinRows,
  rowStatus,
  rowText,
  timeText,
  verdictText,
  versionText,
  winText,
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
  reseed(): void;
}

const fmt = (n: number): string => n.toLocaleString('en-US');

export const HISTORY_SHELL = `<section class="sheet hist" hidden role="dialog" aria-labelledby="hist-title"><header><h2 id="hist-title">紀錄</h2><span class="notice"></span><button type="button" class="close">關閉</button></header>
<div class="hb">
<div class="hl">
<section class="seedbox" aria-labelledby="seed-title"><h3 id="seed-title">種子</h3><dl class="sd now"></dl><p class="foreign" hidden></p><dl class="sd old" hidden></dl><p class="rh"></p><div class="act"><span class="rw"></span><button type="button" class="reseed">換種子</button></div></section>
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
      if (this.state !== null && reseedBlocked(this.state) === '') act.reseed();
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
    const why = reseedBlocked(s);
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
    this.renderRespins(r);
    pairs(must(this.el, '.facts'), [
      ['款式', `${this.t.name}（轉輪）`],
      ['版本', versionText(this.t, r.versionId)],
      ['線注與總押注', `${fmt(r.lineBet)}／${fmt(r.totalBet)}`],
      ['餘額', `${fmt(r.balanceBefore)} → ${fmt(r.balanceAfter)}`],
      ['總贏分', fmt(r.totalWin)],
      ...r.wins.map((w, i): [string, string] => [`中獎 ${i + 1}`, winText(this.t, w, r.wins)]),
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

  /** 基本局之後的觸發與每一轉（game-rules §9.2）；收集與總贏分在下面的贏分明細。 */
  private renderRespins(r: Round): void {
    const rows = respinRows(this.t, r);
    const box = must(this.el, '.rsp');
    box.hidden = rows.length === 0;
    const ol = must(box, 'ol');
    ol.style.setProperty('--rows', String(this.t.rows));
    // 文字只來自款式資料與數字，沒有玩家輸入
    ol.innerHTML = rows
      .map(
        (x) =>
          `<li>${creditBoard(x.credits, x.fresh, `${x.label}：${x.note}`)}<p class="rn"><b>${x.label}</b><span>${x.note}</span></p></li>`,
      )
      .join('');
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
    out.textContent = v === null ? '' : verdictText(v);
    out.dataset['ok'] = v === null ? '' : String(v.ok);
    must(this.el, '.steps').replaceChildren(
      ...(v?.steps ?? []).map((s) => {
        const li = el('li', '', s.ok ? 'ok' : 'ng');
        li.append(el('span', s.ok ? '相符' : '不符', 'mk'), el('span', STEP[s.key], 'nm'));
        if (s.note !== '') li.append(el('span', s.note, 'nt'));
        if (s.diffs.length > 0) {
          const dl = el('dl', '', 'df');
          for (const d of s.diffs) {
            const [field, recorded, computed] = diffText(d);
            dl.append(el('dt', field), el('dd', `紀錄 ${recorded}`), el('dd', `重算 ${computed}`));
          }
          li.append(dl);
        }
        return li;
      }),
    );
  }
}
