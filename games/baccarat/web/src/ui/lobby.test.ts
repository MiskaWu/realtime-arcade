// 回大廳入口：照三款共用的規格（協調線 2026-12-10 定稿）推導，不看 lobby.ts 怎麼寫。
// 規格：左上角平台外觀的「‹ 大廳」膠囊，href 是 /#<遊戲 id>，觸控目標至少 44×44；
// 百家樂這局已下注、還沒開牌時先問一次（伺服器在玩家離開後照常結算：spec/table.md T-L、protocol.md 的 last_result）。
import { describe, expect, it } from 'vitest';
import type { Phase } from '../shared/domain';
import type { AreaView, ChipTag } from '../state/view';
import { LEAVE_ASK, LEAVE_DIALOG, LOBBY_HREF, LOBBY_LINK, leaveNeedsConfirm } from './lobby';
import css from './style.css?raw';

/** 取出 CSS 裡某個選擇器自己那一塊（選擇器單獨成一個規則時）。 */
function block(selector: string): string {
  const start = css.indexOf(`\n${selector} {`);
  expect(start, `style.css 要有 ${selector} 的規則`).toBeGreaterThanOrEqual(0);
  return css.slice(start, css.indexOf('}', start));
}

describe('回大廳的連結', () => {
  it('指向大廳，錨點是遊戲 id（大廳用它亮起剛剛玩的那款）', () => {
    expect(LOBBY_HREF).toBe('/#baccarat');
  });

  it('是帶 data-testid 與無障礙名稱的連結，字是「大廳」，箭頭圖示不念出來', () => {
    expect(LOBBY_LINK).toMatch(
      /^<a class="lobby-link" href="\/#baccarat" data-testid="lobby-link" aria-label="回大廳">/,
    );
    expect(LOBBY_LINK).toMatch(/<svg [^>]*aria-hidden="true"/);
    expect(LOBBY_LINK).toMatch(/大廳<\/a>$/);
  });

  it('觸控目標至少 44×44：高 44px、最窄 44px', () => {
    const b = block('.lobby-link');
    expect(b).toMatch(/\n {2}height: 44px;/);
    expect(b).toMatch(/\n {2}min-width: 44px;/);
  });

  it('用平台的外觀，不跟牌桌的美術走', () => {
    const b = block('.lobby-link');
    expect(b).toContain('border: 1px solid #64748b;');
    expect(b).toContain('color: #f1f5f9;');
    expect(b).toContain('border-radius: 999px;');
  });
});

describe('先問一次的對話框', () => {
  it('照實寫離開後會怎樣', () => {
    expect(LEAVE_ASK).toBe('這局已下注，離開後會照常開牌結算，下次回來會看到結果。確定回大廳？');
  });

  it('左邊「留在這局」、右邊「回大廳」', () => {
    const stay = LEAVE_DIALOG.indexOf('>留在這局<');
    const go = LEAVE_DIALOG.indexOf('>回大廳<');
    expect(stay).toBeGreaterThan(0);
    expect(go).toBeGreaterThan(stay);
  });
});

const area = (...chips: ChipTag[]): AreaView => ({
  chips,
  total: '',
  look: 'on',
  stake: 0,
  back: 0,
});
const view = (phase: Phase, ...chips: ChipTag[]) => ({
  phase,
  areas: { P: area(), B: area(...chips), T: area() },
});

describe('leaveNeedsConfirm：這局已下注（注已送出或已被接受）、還沒開出結果才先問', () => {
  const cases: readonly [string, ReturnType<typeof view>, boolean][] = [
    ['沒押注、下注中', view('open'), false],
    [
      '只有還沒確認的注（不會送出，離開不損失什麼）',
      view('open', { kind: 'draft', text: '押 100' }),
      false,
    ],
    ['注送出中', view('open', { kind: 'sending', text: '100 送出中' }), true],
    ['已押、還在下注期', view('open', { kind: 'placed', text: '100' }), true],
    ['已押、截止了還沒發牌', view('closing', { kind: 'placed', text: '100' }), true],
    ['已押、發牌中', view('dealing', { kind: 'placed', text: '100' }), true],
    ['已押、結算中', view('settling', { kind: 'placed', text: '100' }), true],
    ['已押、牌桌暫停', view('paused', { kind: 'placed', text: '100' }), true],
    ['結果出來了（贏）', view('result', { kind: 'won', text: '拿回 200（含本金）' }), false],
    ['結果出來了（輸）', view('result', { kind: 'lost', text: '沒中 100' }), false],
    ['本局作廢、注已退回', view('void', { kind: 'placed', text: '100' }), false],
    ['沒押注、只是在看發牌', view('dealing'), false],
  ];
  it.each(cases)('%s', (_, v, want) => {
    expect(leaveNeedsConfirm(v)).toBe(want);
  });
});
