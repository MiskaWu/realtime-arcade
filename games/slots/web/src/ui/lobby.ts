// 回大廳入口：三款同一顆「‹ 大廳」膠囊（規格 platform/web/ui-kit/design/lobby-link.md），外觀是平台的，不跟各款的美術走。
// 老虎機不先問：按下旋轉的那一刻伺服器已經算好整局，轉輪還在轉時離開也不會失去任何東西。

export const LOBBY_HREF = '/#slots';

const ARROW =
  '<svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false"><path d="M10 3L5 8l5 5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';

export const LOBBY_LINK = `<a class="lobby-link" href="${LOBBY_HREF}" data-testid="lobby-link" aria-label="回大廳">${ARROW}大廳</a>`;
