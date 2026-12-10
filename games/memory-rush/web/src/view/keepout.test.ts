import { describe, expect, it } from 'vitest';
import { KEEPOUT_GAP_PX, shiftRightToClear } from './keepout';

// 保留區：左上角回大廳膠囊（螢幕 CSS px）
const pill = { x: 12, y: 8, w: 76, h: 44 };
const gap = KEEPOUT_GAP_PX;

describe('畫布上的字讓開左上角的保留區', () => {
  it('沒有保留區時不動', () => {
    expect(shiftRightToClear({ x: 0, y: 0, w: 100, h: 40 }, null)).toBe(0);
  });

  it('和保留區重疊：往右推到保留區右緣再加間距', () => {
    const r = { x: 60, y: 20, w: 300, h: 40 };
    const dx = shiftRightToClear(r, pill);
    expect(r.x + dx).toBe(pill.x + pill.w + gap);
  });

  it('只差在間距內也要推（貼著不算讓開）', () => {
    const r = { x: pill.x + pill.w + gap - 1, y: 20, w: 100, h: 40 };
    expect(shiftRightToClear(r, pill)).toBe(1);
  });

  it('剛好在間距外：不動', () => {
    expect(shiftRightToClear({ x: pill.x + pill.w + gap, y: 20, w: 100, h: 40 }, pill)).toBe(0);
  });

  it('在保留區下方（間距外）：不動', () => {
    expect(shiftRightToClear({ x: 0, y: pill.y + pill.h + gap, w: 300, h: 40 }, pill)).toBe(0);
  });

  it('推完之後兩者不交疊（含間距），各種寬度與位置都成立', () => {
    for (let x = -50; x <= 200; x += 7) {
      for (let y = -20; y <= 90; y += 9) {
        for (const w of [20, 120, 420]) {
          const r = { x, y, w, h: 54 };
          const nx = x + shiftRightToClear(r, pill);
          const vertical = y < pill.y + pill.h + gap && y + r.h > pill.y - gap;
          const horizontal = nx < pill.x + pill.w + gap && nx + w > pill.x - gap;
          expect(vertical && horizontal, `x=${String(x)} y=${String(y)} w=${String(w)}`).toBe(
            false,
          );
        }
      }
    }
  });
});
