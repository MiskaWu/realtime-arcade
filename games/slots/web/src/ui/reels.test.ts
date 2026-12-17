// 停輪節奏不看還沒停的輪（game-rules §12.2，GLI-19 v4.0 §6.7.1(a)(iii)）：不製造「差一格」的演出；
// 唯一的例外是醞釀，它只看已經停好的第 1 到第 4 輪（驗收 c-slots-fx F5）。轉動時符號調暗，也只看那一輪還在不在轉（F18）。
// 測試環境沒有 DOM：轉輪只用到建元素、樣式、class 與 append，這裡用最小的替身，時間與動畫影格由測試推進。
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import type { Round } from '../shared/domain';
import type { TitleView } from '../shared/domain';
import { NEON_GEODE } from '../shared/titles/neon-geode';
import { NEON_ORCHARD } from '../shared/titles/neon-orchard';
import { Reels, TEASE_MS } from './reels';

class FakeEl {
  className = '';
  innerHTML = '';
  readonly style = { transform: '', height: '', gridTemplateColumns: '' };
  readonly children: FakeEl[] = [];
  private readonly classes = new Set<string>();
  readonly classList = {
    add: (...names: string[]): void => {
      for (const n of names) this.classes.add(n);
    },
    remove: (...names: string[]): void => {
      for (const n of names) this.classes.delete(n);
    },
    toggle: (name: string, on?: boolean): boolean => {
      const next = on ?? !this.classes.has(name);
      if (next) this.classes.add(name);
      else this.classes.delete(name);
      return next;
    },
    contains: (name: string): boolean => this.classes.has(name),
  };
  append(...nodes: FakeEl[]): void {
    this.children.push(...nodes);
  }
  // 屬性與動畫不影響停輪的時刻，替身只記下來
  readonly attrs = new Map<string, string>();
  setAttribute(name: string, value: string): void {
    this.attrs.set(name, value);
  }
  animate(): null {
    return null;
  }
  querySelectorAll(): FakeEl[] {
    return [];
  }
}

const FRAME_MS = 16;
let now = 0;
let frames: FrameRequestCallback[] = [];

beforeEach(() => {
  now = 0;
  frames = [];
  vi.stubGlobal('document', {
    createElement: (): FakeEl => new FakeEl(),
    createElementNS: (): FakeEl => new FakeEl(),
  });
  vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback): number => frames.push(cb));
  vi.spyOn(performance, 'now').mockImplementation(() => now);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function round(
  stops: number[],
  window: string[],
  totalWin: number,
  t: TitleView = NEON_ORCHARD,
): Round {
  return {
    roundId: 'r',
    titleId: t.id,
    versionId: 'rtp96',
    versionHash: 'h',
    rulesVersion: 1,
    lineBet: 1,
    totalBet: 10,
    commit: 'c',
    clientSeed: 's',
    nonce: 0,
    stops,
    window,
    wins:
      totalWin > 0
        ? [{ line: 1, symbol: 'WILD', count: 5, multiplier: totalWin, amount: totalWin }]
        : [],
    totalWin,
    balanceBefore: 1000,
    balanceAfter: 990 + totalWin,
    timeMs: 0,
    values: [],
    subs: [],
  };
}

const fill = (id: string): string[] => Array<string>(15).fill(id);

/** 三種結果：沒中、大獎、前兩輪是 7 第三輪差一格。停點都和轉輪的初始盤面不同，減少動態效果時每一輪也看得到跳到結果的那一刻。 */
const RESULTS: readonly Round[] = [
  round([3, 5, 7, 9, 13], fill('CHERRY'), 0),
  round([1, 0, 0, 0, 0], fill('WILD'), 1000),
  round([2, 1, 18, 22, 27], [...fill('SEVEN').slice(0, 6), ...fill('LEMON').slice(6)], 0),
];

/** 按下旋轉後在 arriveAt 收到結果，逐影格推進；回傳每一輪最後一次移動的時刻與全部停好的時刻。 */
function stopTimes(
  r: Round,
  arriveAt: number,
  still: boolean,
  t: TitleView = NEON_ORCHARD,
): { reels: number[]; done: number; teased: number[]; dimmed: number[] } {
  now = 0;
  frames = [];
  const reels = new Reels(t, () => still);
  const els = (reels.el as unknown as FakeEl).children.slice(0, t.reels);
  const strips = els.map((reel) => reel.children[0] ?? new FakeEl());
  const last = strips.map((s) => s.style.transform);
  const settled = strips.map(() => -1);
  /** 每一輪亮著醞釀外框的時段：[開始, 結束]；沒亮過是空的。 */
  const teased: number[] = [];
  /** 每一輪符號調暗的最後一個影格；沒暗過是 -1。 */
  const dimmed = els.map(() => -1);
  let done = -1;
  reels.roll();
  for (now = 0; now <= 10_000 && done < 0; now += FRAME_MS) {
    if (now === arriveAt) reels.land(r, () => (done = now));
    const run = frames;
    frames = [];
    for (const cb of run) cb(now);
    strips.forEach((s, i) => {
      if (s.style.transform === last[i]) return;
      last[i] = s.style.transform;
      settled[i] = now;
    });
    els.forEach((e, i) => {
      if (e.classList.contains('fast')) dimmed[i] = now;
    });
    const on = els[t.reels - 1]?.classList.contains('tease') === true;
    if (on && teased.length === 0) teased.push(now);
    if (!on && teased.length === 1) teased.push(now);
  }
  return { reels: settled, done, teased, dimmed };
}

describe('停輪節奏與結果無關', () => {
  // 到達時間取影格的整數倍：早於最短轉動時間、晚於它；減少動態效果時直接跳到結果，同樣比一次。
  test.each([
    [208, false],
    [1504, false],
    [208, true],
    [1504, true],
  ])(
    '%i ms 收到結果、減少動態效果 %s：不同結果的每一輪停下時刻與全部停好的時刻完全相同',
    (arrive, still) => {
      const [first, ...rest] = RESULTS.map((r) => stopTimes(r, arrive, still));
      expect(first?.teased).toEqual([]);
      expect(first?.done).toBeGreaterThanOrEqual(Math.max(arrive, 1000));
      expect(first?.reels.every((t) => t > 0)).toBe(true);
      for (const t of rest) expect(t).toEqual(first);
    },
  );
});

/** 每一輪的位置與寫進去的格子，比兩組轉輪停在哪裡用。 */
function board(reels: Reels): string[] {
  return (reels.el as unknown as FakeEl).children.slice(0, NEON_ORCHARD.reels).map((reel) => {
    const strip = reel.children[0] ?? new FakeEl();
    return `${strip.style.transform}|${strip.children.map((c) => c.innerHTML).join(',')}`;
  });
}

describe('接回的局直接停在最後一盤（game-rules §12.4–§12.6「播放途中斷線」；L-1604）', () => {
  test.each(RESULTS.map((r, i) => [i, r] as const))(
    '結果 %i：不轉、不要影格，每一輪的位置與格子和照常停輪停好時相同',
    (_, r) => {
      now = 0;
      frames = [];
      const landed = new Reels(NEON_ORCHARD, () => false);
      landed.land(r, () => undefined);
      for (now = 0; now <= 10_000 && landed.rolling; now += FRAME_MS) {
        const run = frames;
        frames = [];
        for (const cb of run) cb(now);
      }
      expect(landed.rolling).toBe(false);
      frames = [];
      const jumped = new Reels(NEON_ORCHARD, () => false);
      jumped.jump(r);
      expect(frames).toEqual([]);
      expect(jumped.rolling).toBe(false);
      expect(board(jumped)).toEqual(board(landed));
    },
  );
});

/** 第三款的盤面：第 1 到第 4 輪放 c 顆晶簇（其餘 J），第 5 輪另給。 */
function geodeRound(c: number, last: readonly string[]): Round {
  const head = Array.from({ length: 12 }, (_, i) => (i < c ? 'CLUSTER' : 'JACK'));
  return round([3, 5, 7, 9, 13], [...head, ...last], 0, NEON_GEODE);
}

describe('醞釀只看已經停好的輪（game-rules §12.2；驗收 c-slots-fx F5）', () => {
  test('前 4 輪相同時，第 5 輪補滿或沒補滿，每一輪停下的時刻與外框亮起的時段完全相同', () => {
    for (const c of [3, 4, 5]) {
      const full = stopTimes(geodeRound(c, ['CLUSTER', 'KING', 'CLUSTER']), 208, false, NEON_GEODE);
      const empty = stopTimes(geodeRound(c, ['JACK', 'QUEEN', 'KING']), 208, false, NEON_GEODE);
      expect(full, `前 4 輪 ${String(c)} 顆`).toEqual(empty);
    }
  });

  test('醞釀的局：前 4 輪照常，第 5 輪晚停一段；外框在第 4 輪停好之後亮起、第 5 輪停好時熄掉', () => {
    const plain = stopTimes(geodeRound(3, ['JACK', 'QUEEN', 'KING']), 208, false, NEON_GEODE);
    const tease = stopTimes(geodeRound(4, ['JACK', 'QUEEN', 'KING']), 208, false, NEON_GEODE);
    expect(plain.teased).toEqual([]);
    expect(tease.reels.slice(0, 4)).toEqual(plain.reels.slice(0, 4));
    const late = (tease.reels[4] ?? 0) - (plain.reels[4] ?? 0);
    expect(Math.abs(late - TEASE_MS)).toBeLessThanOrEqual(FRAME_MS);
    expect(tease.teased).toHaveLength(2);
    expect(tease.teased[0]).toBeGreaterThanOrEqual(tease.reels[3] ?? Infinity);
    expect(tease.teased[1]).toBeGreaterThanOrEqual(tease.reels[4] ?? Infinity);
  });

  test('減少動態時不醞釀：不晚停、不亮外框', () => {
    const plain = stopTimes(geodeRound(3, ['JACK', 'QUEEN', 'KING']), 208, true, NEON_GEODE);
    const tease = stopTimes(geodeRound(4, ['JACK', 'QUEEN', 'KING']), 208, true, NEON_GEODE);
    expect(tease).toEqual(plain);
    expect(tease.teased).toEqual([]);
  });
});

describe('轉動時符號調暗（game-rules §12.3「閃光」；驗收 c-slots-fx F18）', () => {
  test('每一輪轉的時候暗著，開始停的那一刻恢復，停好之後不再暗；結果不同也一樣', () => {
    const [first, ...rest] = RESULTS.map((r) => stopTimes(r, 208, false));
    if (first === undefined) throw new Error('沒有結果可比');
    first.dimmed.forEach((last, i) => {
      // 停輪的動畫 300 ms：調暗在它開始之前就結束
      expect(last, `第 ${String(i + 1)} 輪`).toBeGreaterThan(900);
      expect(last).toBeLessThanOrEqual((first.reels[i] ?? 0) - 300 + FRAME_MS);
    });
    for (const t of rest) expect(t.dimmed).toEqual(first.dimmed);
  });

  test('醞釀的第 5 輪暗到它開始停；減少動態時不轉也不暗', () => {
    const tease = stopTimes(geodeRound(4, ['JACK', 'QUEEN', 'KING']), 208, false, NEON_GEODE);
    expect((tease.dimmed[4] ?? 0) - (tease.dimmed[3] ?? 0)).toBeGreaterThanOrEqual(TEASE_MS);
    expect(
      stopTimes(geodeRound(4, ['JACK', 'QUEEN', 'KING']), 208, true, NEON_GEODE).dimmed,
    ).toEqual([-1, -1, -1, -1, -1]);
  });

  test('這一局沒有成立：停回原來的盤面，也恢復亮度', () => {
    now = 0;
    frames = [];
    const reels = new Reels(NEON_ORCHARD, () => false);
    const els = (reels.el as unknown as FakeEl).children.slice(0, NEON_ORCHARD.reels);
    reels.roll();
    now = FRAME_MS;
    for (const cb of frames.splice(0)) cb(now);
    expect(els.every((e) => e.classList.contains('fast'))).toBe(true);
    reels.cancel();
    expect(els.some((e) => e.classList.contains('fast'))).toBe(false);
  });
});
