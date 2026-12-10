// 回大廳入口（規格 platform/web/ui-kit/design/lobby-link.md）：三款同一顆膠囊、同一套平台外觀；老虎機轉輪在轉時結果已經定了，直接走、不問。
import { describe, expect, it } from 'vitest';
import css from './styles.css?raw';
import { LOBBY_HREF, LOBBY_LINK } from './lobby';

/** 取出某個選擇器（整行完全相同）的宣告區塊。 */
function block(selector: string): string {
  const start = css.indexOf(`\n${selector} {\n`);
  expect(start, `styles.css 沒有 ${selector}`).toBeGreaterThanOrEqual(0);
  return css.slice(start, css.indexOf('\n}', start));
}

describe('回大廳入口', () => {
  it('連到大廳上老虎機那張卡', () => {
    expect(LOBBY_HREF).toBe('/#slots');
  });

  it('是一個連結，測試代號與無障礙名稱照規格，箭頭不念', () => {
    expect(LOBBY_LINK).toMatch(
      /^<a class="lobby-link" href="\/#slots" data-testid="lobby-link" aria-label="回大廳">/,
    );
    expect(LOBBY_LINK).toMatch(/<svg [^>]*aria-hidden="true"/);
    expect(LOBBY_LINK.endsWith('大廳</a>')).toBe(true);
  });

  it('不攔點擊：沒有對話框，也沒有 data-h 這類給程式綁事件的標記', () => {
    expect(LOBBY_LINK).not.toMatch(/dialog|data-h=/);
  });

  it('觸控目標至少 44×44，外觀用平台色票', () => {
    const b = block('.lobby-link');
    expect(b).toContain('height: 44px;');
    expect(b).toContain('min-width: 44px;');
    expect(b).toContain('border: 1px solid #64748b;');
    expect(b).toContain('color: #f1f5f9;');
    expect(b).toContain('border-radius: 999px;');
  });

  it('離畫面左緣至少 12px、上緣至少 8px，瀏海機再照安全區往內', () => {
    // 膠囊是上列第一個元素，離邊緣的距離就是外框的內距；u 小於 1 的小螢幕也不能低於規格的下限。
    const shell = block('.g,\n.sheet,\n.stop');
    expect(shell).toContain('max(calc(8 * var(--u)), 8px, env(safe-area-inset-top))');
    expect(shell).toContain('max(calc(16 * var(--u)), 12px, env(safe-area-inset-left))');
    expect(css).toContain(
      'padding-inline: max(calc(12 * var(--u)), 12px, env(safe-area-inset-left));',
    );
  });
});
