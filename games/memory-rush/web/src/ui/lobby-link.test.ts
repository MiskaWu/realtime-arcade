import { describe, expect, it } from 'vitest';
import { Phase } from '../shared/rules';
import { LEAVE_MESSAGE, LEAVE_TITLE, LOBBY_HREF, leaveNeedsConfirm } from './lobby-link';

describe('回大廳（lobby-link-spec）', () => {
  it('連到大廳並帶本款的錨點，大廳據此亮起剛剛玩的這款', () => {
    expect(LOBBY_HREF).toBe('/#memory-rush');
  });

  // 先問的條件：離開會失去東西才問。房間憑證只在記憶體裡，離開頁面就回不到這一場（game-rules §2：斷線只能重連回原座位）。
  // 結算面板出現的同時 inRoom 變成 false：伺服器已結算、面板還沒出現的那一小段也要問，不然玩家看不到結算。
  it.each([
    ['配對前', false, Phase.Unspecified, false],
    ['進房後等人', true, Phase.Waiting, false],
    ['開局倒數', true, Phase.Countdown, false],
    ['對局中', true, Phase.Playing, true],
    ['Boss 時段', true, Phase.Boss, true],
    ['伺服器已結算、面板還沒出現', true, Phase.Settling, true],
    ['結算面板出現後', false, Phase.Settling, false],
    ['房間關閉', true, Phase.Closed, false],
    ['已離房（上一局停在對局中的階段）', false, Phase.Playing, false],
  ] as const)('%s：先問 = %s', (_name, inRoom, phase, want) => {
    expect(leaveNeedsConfirm(inRoom, phase)).toBe(want);
  });

  it('確認框照實寫離開的後果，標題是問句、不和按鈕重複', () => {
    expect(LEAVE_TITLE).toBe('離開這一局？');
    expect(LEAVE_MESSAGE).toContain('不能再回到這一場');
    expect(LEAVE_MESSAGE).toContain('看不到這局的結算');
    // 對局還在跑與面板還沒出現兩種情況都要成立，所以不寫「對局還在進行」
    expect(LEAVE_MESSAGE).not.toContain('進行');
  });
});
