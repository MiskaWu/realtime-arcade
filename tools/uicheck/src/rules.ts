// UI 檢查的規則（docs/handoff/09 §5 能用機器判斷的部分）：輸入是頁面量出的外框快照，輸出違規清單。純函式。
import type { Limits } from './limits';

export const RULE_IDS = [
  'overlap',
  'occluded',
  'offscreen',
  'touch-target',
  'spacing',
  'font-size',
  'notice',
] as const;
export type RuleId = (typeof RULE_IDS)[number];

export interface Rect {
  readonly x: number;
  readonly y: number;
  readonly w: number;
  readonly h: number;
}

/** 一個被檢查的元件（帶測試標記，或可互動）。 */
export interface Box {
  readonly id: number;
  /** 給人看的描述：標籤、測試標記、class、前幾個字。 */
  readonly label: string;
  readonly rect: Rect;
  readonly interactive: boolean;
  /** 也被收集到、而且包住它的元件 id（祖先與子孫不算重疊）。 */
  readonly ancestors: readonly number[];
  /** 中心點用 elementFromPoint 取到的：'self'（自己或子孫），或蓋住它的元素描述。 */
  readonly hit: string;
  /** 這個元件豁免的規則（呼叫端的 ignore 設定，附理由寫在報告）。 */
  readonly ignore: readonly RuleId[];
}

export interface TextBox {
  readonly label: string;
  /** 實際顯示的字級（computed font-size × 外框縮放）。 */
  readonly fontPx: number;
  readonly rect: Rect;
}

export interface NoticeBox {
  readonly label: string;
  readonly rect: Rect;
  readonly visible: boolean;
  readonly hit: string;
  readonly fontPx: number;
}

export interface Snapshot {
  readonly viewport: { readonly width: number; readonly height: number };
  readonly boxes: readonly Box[];
  readonly texts: readonly TextBox[];
  /** 找到的純積分聲明；找不到是 null。 */
  readonly notice: NoticeBox | null;
}

export interface Violation {
  readonly rule: RuleId;
  readonly target: string;
  readonly other?: string;
  readonly detail: string;
  readonly rect: Rect;
}

export interface EvaluateOptions {
  /** 這個畫面要不要有聲明（B13：每個畫面都要；預設要）。 */
  readonly requireNotice?: boolean;
}

const px = (n: number): string => String(Math.round(n * 10) / 10);

function intersection(a: Rect, b: Rect): { w: number; h: number } {
  const w = Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x);
  const h = Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y);
  return { w: Math.max(0, w), h: Math.max(0, h) };
}

/** 兩個外框之間最近的距離（重疊時是 0）。 */
function gap(a: Rect, b: Rect): number {
  const dx = Math.max(0, b.x - (a.x + a.w), a.x - (b.x + b.w));
  const dy = Math.max(0, b.y - (a.y + a.h), a.y - (b.y + b.h));
  return Math.hypot(dx, dy);
}

function related(a: Box, b: Box): boolean {
  return a.ancestors.includes(b.id) || b.ancestors.includes(a.id);
}

function offscreenSides(r: Rect, vw: number, vh: number): string[] {
  const eps = 0.5;
  const sides: string[] = [];
  if (r.x < -eps) sides.push(`左 ${px(-r.x)}`);
  if (r.y < -eps) sides.push(`上 ${px(-r.y)}`);
  if (r.x + r.w > vw + eps) sides.push(`右 ${px(r.x + r.w - vw)}`);
  if (r.y + r.h > vh + eps) sides.push(`下 ${px(r.y + r.h - vh)}`);
  return sides;
}

const skip = (b: Box, rule: RuleId): boolean => b.ignore.includes(rule);

function pairs(boxes: readonly Box[], lim: Limits): Violation[] {
  const out: Violation[] = [];
  for (let i = 0; i < boxes.length; i++) {
    const a = boxes[i];
    if (a === undefined) continue;
    for (let j = i + 1; j < boxes.length; j++) {
      const b = boxes[j];
      if (b === undefined || related(a, b)) continue;
      const x = intersection(a.rect, b.rect);
      if (x.w > lim.overlapTolerancePx && x.h > lim.overlapTolerancePx) {
        if (!skip(a, 'overlap') && !skip(b, 'overlap')) {
          out.push({
            rule: 'overlap',
            target: a.label,
            other: b.label,
            detail: `交疊 ${px(x.w)}×${px(x.h)}`,
            rect: a.rect,
          });
        }
        continue;
      }
      if (!a.interactive || !b.interactive || skip(a, 'spacing') || skip(b, 'spacing')) continue;
      const g = gap(a.rect, b.rect);
      if (g < lim.minGapPx) {
        out.push({
          rule: 'spacing',
          target: a.label,
          other: b.label,
          detail: `間距 ${px(g)} px，至少 ${String(lim.minGapPx)}`,
          rect: a.rect,
        });
      }
    }
  }
  return out;
}

function single(b: Box, vw: number, vh: number, lim: Limits): Violation[] {
  const out: Violation[] = [];
  const sides = offscreenSides(b.rect, vw, vh);
  if (sides.length > 0 && !skip(b, 'offscreen')) {
    out.push({
      rule: 'offscreen',
      target: b.label,
      detail: `超出畫面：${sides.join('、')} px`,
      rect: b.rect,
    });
  }
  if (!b.interactive) return out;
  if (b.hit !== 'self' && !skip(b, 'occluded')) {
    out.push({ rule: 'occluded', target: b.label, detail: `中心點被 ${b.hit} 蓋住`, rect: b.rect });
  }
  if ((b.rect.w < lim.minTouchPx || b.rect.h < lim.minTouchPx) && !skip(b, 'touch-target')) {
    out.push({
      rule: 'touch-target',
      target: b.label,
      detail: `${px(b.rect.w)}×${px(b.rect.h)}，至少 ${String(lim.minTouchPx)}×${String(lim.minTouchPx)}`,
      rect: b.rect,
    });
  }
  return out;
}

function noticeIssues(s: Snapshot, lim: Limits): string[] {
  const n = s.notice;
  if (n === null) return ['找不到「純積分，無儲值、無兌換」聲明'];
  if (!n.visible) return [`看不見（隱藏、透明或大小不到 2×2）`];
  const issues: string[] = [];
  const sides = offscreenSides(n.rect, s.viewport.width, s.viewport.height);
  if (sides.length > 0) issues.push(`超出畫面：${sides.join('、')} px`);
  if (n.hit !== 'self') issues.push(`中心點被 ${n.hit} 蓋住`);
  if (n.fontPx < lim.minFontPx) {
    issues.push(`字級 ${px(n.fontPx)} px，至少 ${String(lim.minFontPx)}`);
  }
  return issues;
}

/** 對一張快照套用全部規則。 */
export function evaluate(s: Snapshot, lim: Limits, opts: EvaluateOptions = {}): Violation[] {
  const out: Violation[] = [];
  out.push(...pairs(s.boxes, lim));
  for (const b of s.boxes) out.push(...single(b, s.viewport.width, s.viewport.height, lim));
  for (const t of s.texts) {
    if (t.fontPx < lim.minFontPx) {
      out.push({
        rule: 'font-size',
        target: t.label,
        detail: `字級 ${px(t.fontPx)} px，至少 ${String(lim.minFontPx)}`,
        rect: t.rect,
      });
    }
  }
  if (opts.requireNotice ?? true) {
    const rect = s.notice?.rect ?? { x: 0, y: 0, w: 0, h: 0 };
    for (const detail of noticeIssues(s, lim)) {
      out.push({ rule: 'notice', target: s.notice?.label ?? '（無）', detail, rect });
    }
  }
  return out;
}
