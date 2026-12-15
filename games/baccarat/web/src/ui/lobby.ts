// 回大廳入口（三款共用的規格，協調線 2026-12-10 定稿）：左上角平台外觀的「‹ 大廳」膠囊，不跟牌桌的美術走。
// 這局已下注、還沒開牌時先問一次；只讀畫面狀態，不改 state、net 與規則。
import type { View } from '../state/view';

/** 錨點是遊戲 id：大廳用它把剛剛玩的那款亮起來。 */
export const LOBBY_HREF = '/#baccarat';

const ARROW =
  '<svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false"><path d="M10 3L5 8l5 5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';

export const LOBBY_LINK = `<a class="lobby-link" href="${LOBBY_HREF}" data-testid="lobby-link" aria-label="回大廳">${ARROW}大廳</a>`;

/** 照實寫：玩家離開後伺服器照常處理他的注（spec/table.md T-L），下次進來的第一份快照附上那局結果（protocol.md last_result）。 */
export const LEAVE_ASK = '這局已下注，離開後會照常開牌結算，下次回來會看到結果。確定回大廳？';

export const LEAVE_DIALOG = `<div class="leave modal" data-h="leave" hidden>
  <div role="alertdialog" aria-modal="true" aria-labelledby="leave-ask">
    <p id="leave-ask">${LEAVE_ASK}</p>
    <div class="leave-acts">
      <button type="button" class="stay" data-leave="stay">留在這局</button>
      <button type="button" class="go" data-leave="go">回大廳</button>
    </div>
  </div>
</div>`;

/**
 * 這局已下注、還沒開出結果：自己有送出中或已被接受的注。
 * 只有還沒確認的注不算（不會送出，離開不損失什麼）；結果出來了、或本局作廢已退回，也直接走。
 */
export function leaveNeedsConfirm(v: Pick<View, 'phase' | 'areas'>): boolean {
  if (v.phase === 'result' || v.phase === 'void') return false;
  return Object.values(v.areas).some((a) =>
    a.chips.some((t) => t.kind === 'placed' || t.kind === 'sending'),
  );
}
