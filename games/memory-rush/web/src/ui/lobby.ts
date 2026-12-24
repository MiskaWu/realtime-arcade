// 大廳：輸入名稱、開始配對；配對中與錯誤狀態也顯示在這裡。
import { el } from './dom';
import { NOTICE } from './notice';

export interface LobbyHandlers {
  onStart(name: string): void;
}

export class Lobby {
  readonly root: HTMLElement;
  private readonly input: HTMLInputElement;
  private readonly start: HTMLButtonElement;
  private readonly msg: HTMLElement;

  constructor(parent: HTMLElement, handlers: LobbyHandlers) {
    const root = el('section', 'panel lobby');
    this.root = root;
    root.setAttribute('aria-labelledby', 'lobby-title');
    const h = el('h1', '', '搶記憶體');
    h.id = 'lobby-title';
    const intro = el(
      'p',
      'hint',
      '四人同場射擊電路板上的記憶體零件。按住連射、拖曳瞄準，押注 1／2／5，打下來的零件依局終行情計價。',
    );
    const row = el('div', 'row');
    const label = el('label', '', '名稱 ');
    this.input = el('input');
    this.input.maxLength = 16;
    this.input.autocomplete = 'off';
    this.input.value = '玩家';
    this.input.dataset['testid'] = 'name';
    label.append(this.input);
    this.start = el('button', 'primary', '開始配對');
    this.start.type = 'button';
    this.start.dataset['testid'] = 'start';
    const go = (): void => {
      const name = this.input.value.trim();
      handlers.onStart(name === '' ? '玩家' : name);
    };
    this.start.addEventListener('click', go);
    this.input.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') go();
    });
    row.append(label, this.start);
    this.msg = el('p', 'hint');
    this.msg.setAttribute('role', 'status');
    this.msg.dataset['testid'] = 'lobby-status';
    // 純積分聲明（screens-and-states.md §4 的 inline 外觀）：大廳頁尾一行短句
    const notice = el('p', 'notice', NOTICE);
    notice.dataset['testid'] = 'points-only-notice';
    root.append(h, intro, row, this.msg, notice);
    parent.append(root);
  }

  show(): void {
    this.root.hidden = false;
    this.setBusy(false, '');
  }

  hide(): void {
    this.root.hidden = true;
  }

  setBusy(busy: boolean, text: string): void {
    this.start.disabled = busy;
    this.input.disabled = busy;
    this.msg.classList.remove('error');
    this.msg.textContent = text;
  }

  setError(text: string): void {
    this.setBusy(false, text);
    this.msg.classList.add('error');
  }
}
