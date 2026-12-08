import { describe, expect, test } from 'vitest';
import { RejectReason } from '../shared/rules';
import { FireInput } from './fire-input';

/** 冷卻早就過了，開一次看看；回傳扳機有沒有去試。 */
function tries(input: FireInput, result = 1): boolean {
  let n = 0;
  input.poll(0, 0, () => {
    n++;
    return result;
  });
  return n > 0;
}

describe('開火的輸入', () => {
  test('第二根手指不搶：不扣扳機、不瞄準，放開它也不停火', () => {
    const input = new FireInput();
    expect(input.pointerDown(1)).toBe(true);
    expect(input.pointerDown(2)).toBe(false);
    expect(input.aims(1, false)).toBe(true);
    expect(input.aims(2, true)).toBe(false);
    expect(input.pointerUp(2)).toBe(false);
    expect(tries(input)).toBe(true);
    expect(tries(input)).toBe(true);
    expect(input.pointerUp(1)).toBe(true);
    expect(tries(input)).toBe(false);
  });

  test('沒有按著時，只有滑鼠移動算瞄準', () => {
    const input = new FireInput();
    expect(input.aims(1, true)).toBe(true);
    expect(input.aims(1, false)).toBe(false);
  });

  test('籌碼不夠停火之後，手指還按著：移動照樣瞄準，不會自己恢復', () => {
    const input = new FireInput();
    input.pointerDown(1);
    tries(input, -RejectReason.InsufficientChips);
    expect(tries(input)).toBe(false);
    expect(input.aims(1, false)).toBe(true);
    expect(input.pointerDown(2)).toBe(false);
  });

  test('全部放開：停火、不再認得原本的手指與空白鍵，重新按下立刻算數', () => {
    const input = new FireInput();
    input.pointerDown(1);
    input.spaceDown();
    tries(input);
    input.releaseAll();
    expect(tries(input)).toBe(false);
    expect(input.spaceHeld).toBe(false);
    expect(input.aims(1, false)).toBe(false);
    expect(input.pointerUp(1)).toBe(false);
    expect(input.pointerDown(2)).toBe(true);
    expect(tries(input)).toBe(true);
  });
});
