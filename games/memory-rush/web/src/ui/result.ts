// 結算面板與「我要驗牌」面板（art-direction §7、game-rules §12）。
import type { RoundResultMsg } from '../shared/domain';
import { formatInt, formatPrice } from '../shared/format';
import { KINDS, NUM_KINDS } from '../shared/rules';
import type { VerifyItem } from '../state/verify';
import { el } from './dom';
import { NOTICE_FULL } from './notice';

/**
 * 純積分聲明（screens-and-states.md §4 的 block 外觀）：一段完整句，放在固定在底部的動作列左邊。
 * 放在捲動的內容裡的話，矮螢幕上會被動作列蓋住、要捲到底才看得到。
 */
function noticeBlock(): HTMLElement {
  const p = el('p', 'notice', NOTICE_FULL);
  p.dataset['testid'] = 'points-only-notice';
  return p;
}

export interface ResultHandlers {
  onAgain(): void;
  onVerify(): void;
}

export class ResultPanel {
  readonly root: HTMLElement;
  private readonly body: HTMLElement;
  private readonly againBtn: HTMLButtonElement;
  private readonly verifyBtn: HTMLButtonElement;

  constructor(parent: HTMLElement, handlers: ResultHandlers) {
    const root = el('section', 'panel result');
    this.root = root;
    root.dataset['testid'] = 'result';
    root.setAttribute('aria-labelledby', 'result-title');
    const h = el('h2', '', '本局結算');
    h.id = 'result-title';
    this.body = el('div');
    // 動作列靠右：主要動作「再來一局」在最右，次要的「我要驗牌」在它左邊（art-direction §7、版面與狀態稿 §5.4）
    const row = el('div', 'row actions');
    this.againBtn = el('button', 'primary', '再來一局');
    this.againBtn.type = 'button';
    this.againBtn.dataset['testid'] = 'again';
    this.againBtn.addEventListener('click', () => {
      handlers.onAgain();
    });
    this.verifyBtn = el('button', '', '我要驗牌');
    this.verifyBtn.type = 'button';
    this.verifyBtn.dataset['testid'] = 'verify';
    this.verifyBtn.addEventListener('click', () => {
      handlers.onVerify();
    });
    row.append(noticeBlock(), this.verifyBtn, this.againBtn);
    root.append(h, this.body, row);
    root.hidden = true;
    parent.append(root);
  }

  /** 從驗牌回來：焦點回到打開驗牌的那顆按鈕（#69：原本掉到頁面本身）。 */
  focusVerify(): void {
    this.verifyBtn.focus({ preventScroll: true });
  }

  /** 顯示結算；按鈕先停用，等 arm() 才能按：上一刻還在按的人不會誤觸（state/result-guard.ts）。 */
  show(r: RoundResultMsg, mySeat: number): void {
    const table = el('table');
    const head = el('tr');
    for (const t of ['名次', '玩家', '籌碼', '庫存估值', '分數']) head.append(el('th', '', t));
    table.append(head);
    const rows = [...r.results].sort((a, b) => a.rank - b.rank);
    for (const p of rows) {
      const tr = el('tr', p.seat === mySeat ? 'me' : '');
      tr.dataset['seat'] = String(p.seat);
      const name = p.seat === mySeat ? '你' : p.displayName + (p.isBot ? ' [bot]' : '');
      tr.append(
        el('td', '', String(p.rank)),
        el('td', '', `${String(p.seat + 1)}P ${name}`),
        el('td', '', formatInt(p.chips)),
        el('td', '', `+${formatInt(p.inventoryValue)}`),
        el('td', '', formatInt(p.score)),
      );
      table.append(tr);
    }
    const prices: string[] = [];
    for (let k = 0; k < NUM_KINDS; k++) {
      prices.push(`${KINDS[k]?.short ?? '?'} ${formatPrice(r.finalPrices[k] ?? 0)}`);
    }
    this.body.replaceChildren(table, el('p', 'hint', `結算行情：${prices.join('  ')}`));
    this.againBtn.disabled = true;
    this.verifyBtn.disabled = true;
    this.root.hidden = false;
  }

  /** 開放按鈕，焦點放在主要動作。 */
  arm(): void {
    this.againBtn.disabled = false;
    this.verifyBtn.disabled = false;
    this.againBtn.focus({ preventScroll: true });
  }

  hide(): void {
    this.root.hidden = true;
  }
}

export class VerifyPanel {
  readonly root: HTMLElement;
  private readonly list: HTMLElement;
  private readonly overall: HTMLElement;
  private readonly title: HTMLElement;

  constructor(parent: HTMLElement, onClose: () => void) {
    const root = el('section', 'panel verify');
    this.root = root;
    root.dataset['testid'] = 'verify-panel';
    root.setAttribute('aria-labelledby', 'verify-title');
    const h = el('h2', '', '我要驗牌');
    h.id = 'verify-title';
    h.tabIndex = -1; // 打開時焦點放在標題：讀屏先讀到這是哪個畫面，按鈕不會被誤按
    this.title = h;
    const intro = el(
      'p',
      'hint',
      '這一局的隨機結果在開局前就已鎖定，你可以自己重算一遍：以下每一項都是用局終公開的種子在你的瀏覽器裡重算的。',
    );
    this.overall = el('p');
    this.overall.dataset['testid'] = 'verify-overall';
    this.list = el('div');
    const honest = el(
      'p',
      'hint',
      '誠實聲明：承諾－揭露能證明伺服器沒有在局中更換隨機性；它不能證明種子不是事先挑過的。把各玩家提供的 nonce 混入種子列為後續項目。',
    );
    // 動作列和結算一樣靠右：主要動作「回結算」在右下（版面稿 §5.5）
    const row = el('div', 'row actions');
    const close = el('button', 'primary', '回結算');
    close.type = 'button';
    close.dataset['testid'] = 'verify-close';
    close.addEventListener('click', onClose);
    row.append(noticeBlock(), close);
    root.append(h, intro, this.overall, this.list, honest, row);
    root.hidden = true;
    parent.append(root);
  }

  show(items: readonly VerifyItem[]): void {
    const nodes: HTMLElement[] = [];
    for (const it of items) {
      const d = el('details', 'verify-item');
      d.dataset['verifyItem'] = it.key;
      d.dataset['ok'] = String(it.ok);
      const s = el('summary');
      s.append(el('span', 'mark', it.ok ? '✔' : '✘'), el('b', '', it.title), ` — ${it.summary}`);
      d.append(s);
      if (it.details.length > 0) d.append(el('pre', '', it.details.join('\n')));
      if (it.table.length > 0) {
        const wrap = el('div', 'scroll');
        const table = el('table');
        it.table.forEach((row, i) => {
          const tr = el('tr');
          for (const cell of row) tr.append(el(i === 0 ? 'th' : 'td', '', cell));
          table.append(tr);
        });
        wrap.append(table);
        d.append(wrap);
      }
      nodes.push(d);
    }
    this.list.replaceChildren(...nodes);
    const bad = items.filter((i) => !i.ok);
    this.overall.textContent =
      bad.length === 0
        ? `全部 ${String(items.length)} 項吻合。`
        : `${String(bad.length)} 項不符：${bad.map((i) => i.title).join('、')}（展開看是哪個 tick）。`;
    this.overall.className = bad.length === 0 ? '' : 'error';
    this.root.hidden = false;
    this.title.focus({ preventScroll: true });
  }

  hide(): void {
    this.root.hidden = true;
  }
}
