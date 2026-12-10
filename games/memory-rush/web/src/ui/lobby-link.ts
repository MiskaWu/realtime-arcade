// 回大廳膠囊（協調線的 lobby-link-spec，三款同一份外觀與行為）：左上角，平台外觀；
// 離開會失去東西時先問一次，其餘直接走。確認框照平台共用對話框（ui-kit design §6）。
import { Phase, isPlayingPhase } from '../shared/rules';
import { el } from './dom';

/** 大廳用錨點亮起剛剛玩的這款（遊戲 id 用目錄名）。 */
export const LOBBY_HREF = '/#memory-rush';

export const LEAVE_TITLE = '離開這一局？';
/**
 * 房間憑證只在記憶體裡（app/game.ts），離開頁面就回不到這一場；回來會重新登入、重新配對。
 * 座位留到這局結束（game-rules §2，v1 不做 bot 接手），結算只送給還連著的人。
 */
export const LEAVE_MESSAGE = '離開後不能再回到這一場，也看不到這局的結算。';

/**
 * 對局開始了、結算還沒出現在玩家眼前，按下才先問：
 * Playing、Boss，以及伺服器已經結算、面板還沒出現的那一小段（Settling 且還在房內）。
 * 結算面板出現的同時 game.ts 把 inRoom 設成 false，所以「在房內」就是「還沒看到結算」。
 * 開局前的等人與倒數還沒花籌碼，離開不失去什麼。
 */
export function leaveNeedsConfirm(inRoom: boolean, phase: number): boolean {
  return inRoom && (isPlayingPhase(phase) || phase === Phase.Settling);
}

export interface LobbyLinkDeps {
  /** 現在按下要不要先問。 */
  readonly needsConfirm: () => boolean;
  /** 確認框開或關。開著時遊戲輸入要暫停：按住的開火不能在框後面繼續。 */
  readonly onModalChange: (open: boolean) => void;
}

const SVG_NS = 'http://www.w3.org/2000/svg';

function chevron(): SVGSVGElement {
  const svg = document.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('viewBox', '0 0 16 16');
  svg.setAttribute('aria-hidden', 'true');
  svg.setAttribute('focusable', 'false');
  const path = document.createElementNS(SVG_NS, 'path');
  path.setAttribute('d', 'M10 3 5 8l5 5');
  path.setAttribute('fill', 'none');
  path.setAttribute('stroke', 'currentColor');
  path.setAttribute('stroke-width', '2');
  path.setAttribute('stroke-linecap', 'round');
  path.setAttribute('stroke-linejoin', 'round');
  svg.append(path);
  return svg;
}

export class LobbyLink {
  readonly root: HTMLAnchorElement;
  private readonly dialog: HTMLDialogElement;
  private readonly stay: HTMLButtonElement;

  constructor(
    parent: HTMLElement,
    private readonly deps: LobbyLinkDeps,
  ) {
    const a = el('a', 'lobby-link');
    a.href = LOBBY_HREF;
    a.dataset['testid'] = 'lobby-link';
    a.setAttribute('aria-label', '回大廳');
    a.append(chevron(), el('span', '', '大廳'));
    this.root = a;

    // 平台共用對話框：標題、內文、動作列（次要在左、主要在右）；測試標記 dialog、dialog-primary、dialog-secondary
    const dialog = el('dialog', 'leave-dialog');
    dialog.dataset['testid'] = 'dialog';
    dialog.setAttribute('role', 'alertdialog');
    dialog.setAttribute('aria-labelledby', 'leave-title');
    dialog.setAttribute('aria-describedby', 'leave-msg');
    // 內層撐滿對話框：點在 dialog 本身（不是它的子孫）就是點到遮罩
    const box = el('div', 'leave-box');
    const title = el('h2', 'leave-title', LEAVE_TITLE);
    title.id = 'leave-title';
    const msg = el('p', 'leave-msg', LEAVE_MESSAGE);
    msg.id = 'leave-msg';
    const actions = el('div', 'leave-actions');
    this.stay = el('button', 'btn-secondary', '留在這局');
    this.stay.type = 'button';
    this.stay.dataset['testid'] = 'dialog-secondary';
    const go = el('button', 'btn-primary', '回大廳');
    go.type = 'button';
    go.dataset['testid'] = 'dialog-primary';
    actions.append(this.stay, go);
    box.append(title, msg, actions);
    dialog.append(box);
    this.dialog = dialog;

    a.addEventListener('click', (e) => {
      // 開新分頁不會離開這一局，交給瀏覽器
      if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      if (!deps.needsConfirm()) return;
      e.preventDefault();
      this.open();
    });
    this.stay.addEventListener('click', () => {
      dialog.close();
    });
    go.addEventListener('click', () => {
      dialog.close();
      location.assign(LOBBY_HREF);
    });
    dialog.addEventListener('click', (e) => {
      if (e.target === dialog) dialog.close(); // 遮罩
    });
    // 對話框開著時，按鍵只給對話框：數字鍵不換押注（Esc 由瀏覽器關掉對話框）
    dialog.addEventListener('keydown', (e) => {
      e.stopPropagation();
    });
    // Esc、按鈕、點遮罩、sync() 關掉都會走到這裡
    dialog.addEventListener('close', () => {
      deps.onModalChange(false);
    });

    parent.append(a, dialog);
  }

  /** 每幀與結算面板出現前呼叫：離開已經不會失去東西時，框就不該還開著（框裡的話會變成假的）。 */
  sync(): void {
    if (this.dialog.open && !this.deps.needsConfirm()) this.dialog.close();
  }

  private open(): void {
    if (this.dialog.open) return;
    this.dialog.showModal();
    this.deps.onModalChange(true);
    // 主要動作會造成損失，預設焦點放在最不具破壞性的那顆（ui-kit design §1 焦點）
    this.stay.focus();
  }

  hide(): void {
    this.root.hidden = true;
  }
}
