import { describe, expect, test } from 'vitest';
import { Phase } from '../shared/rules';
import { betLook } from './bet-look';

describe('押注鈕的外觀', () => {
  test.each([
    ['對局中付得起', Phase.Playing, 5, 5, 'normal'],
    ['對局中付不起', Phase.Playing, 4, 5, 'poor'],
    ['Boss 時段付不起', Phase.Boss, 0, 1, 'poor'],
    ['還沒開局、籌碼還沒發：先選押注', Phase.Waiting, 0, 5, 'normal'],
    ['倒數中：先選押注', Phase.Countdown, 0, 5, 'normal'],
    ['結算中：停用', Phase.Settling, 100, 1, 'off'],
    ['房間關閉：停用', Phase.Closed, 100, 1, 'off'],
  ])('%s', (_, phase, chips, bet, want) => {
    expect(betLook(phase, chips, bet)).toBe(want);
  });
});
