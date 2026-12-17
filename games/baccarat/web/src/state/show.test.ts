// 一局的演出時間軸：期望值從 art-direction §6.1 推導（時刻、順序、瞇牌、壓縮、略過、重連不補播），不看 show.ts 的寫法。
import { describe, expect, it } from 'vitest';
import art from '../../../docs/art-direction.md?raw';
import type { Dealt, DealtCard, Phase } from '../shared/domain';
import type { Side } from '../shared/rules';
import { AREA_NAME, handPoint } from '../shared/rules';
import type { Show, ShowInput, ShowState, Step } from './show';
import {
  atLeast,
  dealtLive,
  noShow,
  resultArrived,
  SHOW,
  showOf,
  skipShow,
  squeezeHold,
  squeezeOpen,
  STEPS,
} from './show';

/** 發牌開始（伺服器毫秒）。伺服器的節奏：前 4 張每張 700、補牌每張 1,000、翻完停 500（table.md §3）。 */
const D = 1_000_000;

function deal(cards: readonly [number, Side][], winner: Dealt['winner'] = 'P'): Dealt {
  let at = D;
  const out: DealtCard[] = cards.map(([card, side], i) => {
    at += i < 4 ? 700 : 1_000;
    return { card, side, revealAtMs: at };
  });
  return { roundId: 'r', cards: out, winner, playerPoints: 0, bankerPoints: 0 };
}

// 牌的編號：花色 × 13 + 牌面 − 1（♠0 ♥1 ♦2 ♣3）。
// 閒 9♠ K♠ = 9（天生）、莊 2♠ 3♠ = 5，不補。
const natural = deal([
  [8, 'P'],
  [1, 'B'],
  [12, 'P'],
  [2, 'B'],
]);
// 閒 3♣ 2♦ = 5 補 4♠ → 9；莊 K♠ 6♥ = 6 停：閒贏。
const playerDraws = deal([
  [41, 'P'],
  [12, 'B'],
  [27, 'P'],
  [18, 'B'],
  [3, 'P'],
]);
// 閒 6♠ K♠ = 6 停；莊 2♠ 3♥ = 5 補 4♦ → 9：莊贏。
const bankerDraws = deal(
  [
    [5, 'P'],
    [1, 'B'],
    [12, 'P'],
    [15, 'B'],
    [29, 'B'],
  ],
  'B',
);
// 閒 3♣ 2♦ = 5 補 4♠ → 9；莊 K♠ 3♥ = 3 補 5♣ → 8：閒贏。
const bothDraw = deal([
  [41, 'P'],
  [12, 'B'],
  [27, 'P'],
  [15, 'B'],
  [3, 'P'],
  [43, 'B'],
]);

const lastReveal = (d: Dealt): number => d.cards[d.cards.length - 1]?.revealAtMs ?? 0;
const dealUntil = (d: Dealt): number => lastReveal(d) + 500;

function input(
  d: Dealt,
  over: Omit<Partial<ShowInput>, 'show'> & { show?: Partial<ShowState> } = {},
): ShowInput {
  const { show, ...rest } = over;
  return {
    phase: 'dealing',
    dealt: d,
    hasBet: false,
    resultUntilMs: 0,
    ...rest,
    show: { ...dealtLive('r'), ...show },
  };
}

const faces = (v: Show, side: Side): number[] =>
  v.cards[side].filter((c) => c.face).map((c) => c.card);
const backs = (v: Show, side: Side): number => v.cards[side].filter((c) => !c.face).length;

/** 某一張牌（依發牌順序的第 i 張）第一次是牌面的時刻；看不到就是 null。 */
function faceTime(s: ShowInput, i: number, from: number, to: number): number | null {
  const d = s.dealt;
  if (d === null) return null;
  const c = d.cards[i];
  if (c === undefined) return null;
  const nth = d.cards.slice(0, i).filter((x) => x.side === c.side).length;
  for (let t = from; t <= to; t += 10) {
    if (showOf(s, t).cards[c.side][nth]?.face === true) return t;
  }
  return null;
}

describe('參數表和 art-direction §6.1 一致', () => {
  it('每一列都對得上', () => {
    const rows = new Map<string, number>();
    for (const m of art.matchAll(/^\| `([A-Z_]+)` \| ([\d,.]+)(?: ms)? \|/gm)) {
      rows.set(m[1] ?? '', Number((m[2] ?? '').replaceAll(',', '')));
    }
    expect(Object.fromEntries(rows)).toEqual(SHOW);
  });
});

describe('發牌：先閒後莊，牌面不早於翻牌時刻（§6.1 原則 1）', () => {
  it('伺服器的節奏下：閒 1、閒 2 在 1.7、2.1 秒翻開，莊 1、莊 2 在 2.5、2.8 秒', () => {
    const s = input(natural);
    expect([0, 1, 2, 3].map((i) => faceTime(s, i, D, D + 4_000))).toEqual([
      D + 1_700,
      D + 2_500,
      D + 2_100,
      D + 2_800,
    ]);
  });

  it('四張牌背依閒、莊、閒、莊每張隔 150 ms 發出；補牌的牌背最早在翻牌時刻前 1 秒、而且在上一張翻開後 300 ms（報點）才發出', () => {
    const s = input(playerDraws);
    const count = (t: number) => {
      const v = showOf(s, t);
      return v.cards.P.length + v.cards.B.length;
    };
    expect([D - 1, D, D + 149, D + 150, D + 300, D + 450].map(count)).toEqual([0, 1, 1, 2, 3, 4]);
    expect(showOf(s, D + 450).cards).toEqual({
      P: [
        { card: 41, face: false, since: 450 },
        { card: 27, face: false, since: 150 },
      ],
      B: [
        { card: 12, face: false, since: 300 },
        { card: 18, face: false, since: 0 },
      ],
    });
    expect(count(D + 3_099)).toBe(4);
    expect(backs(showOf(s, D + 3_100), 'P')).toBe(1);
    expect(faces(showOf(s, D + 3_800), 'P')).toEqual([41, 27, 3]);
  });

  it('翻牌的 since 從翻開那一刻算起', () => {
    const v = showOf(input(natural), D + 1_800);
    expect(v.cards.P[0]).toEqual({ card: 8, face: true, since: 100 });
  });

  it('重連（快照帶來的局）不重排：照翻牌時刻直接顯示', () => {
    const s = input(natural, { show: { live: false } });
    expect([0, 1, 2, 3].map((i) => faceTime(s, i, D, D + 4_000))).toEqual([
      D + 700,
      D + 1_400,
      D + 2_100,
      D + 2_800,
    ]);
  });

  it('結算中與結果中：沒有在瞇的牌全部是牌面（本機時鐘慢也一樣）', () => {
    for (const phase of ['settling', 'result'] as const) {
      const v = showOf(input(bothDraw, { phase }), D);
      expect(faces(v, 'P')).toEqual([41, 27, 3]);
      expect(faces(v, 'B')).toEqual([12, 15, 43]);
    }
  });
});

describe('報點、天生、說明誰補（§6.1）', () => {
  it('閒 2 翻開後 300 ms 報閒點、顯示 900 ms；天生標「天生 9」並留著', () => {
    const s = input(natural);
    const at = (t: number) => showOf(s, t);
    expect(at(D + 2_399).calls.P).toBe('');
    expect(at(D + 2_400).calls).toEqual({ P: '閒 9 點', B: '' });
    expect(at(D + 2_400).naturals).toEqual({ P: '天生 9', B: '' });
    expect(at(D + 3_299).calls.P).toBe('閒 9 點');
    expect(at(D + 3_300).calls.P).toBe('');
    expect(at(D + 3_100).calls.B).toBe('莊 5 點');
    expect(at(D + 6_000).naturals.P).toBe('天生 9');
  });

  it('兩邊都天生時各標各的；有補牌的局不標', () => {
    const both = deal([
      [7, 'P'],
      [8, 'B'],
      [12, 'P'],
      [12, 'B'],
    ]);
    expect(showOf(input(both), D + 4_000).naturals).toEqual({ P: '天生 8', B: '天生 9' });
    expect(showOf(input(bothDraw), D + 6_000).naturals).toEqual({ P: '', B: '' });
  });

  it.each([
    ['閒補牌', playerDraws, D + 3_100, '閒 5 點，補牌'],
    ['閒停、莊補', bankerDraws, D + 3_100, '閒 6 點停牌，莊 5 點補牌'],
    ['閒補過之後莊補', bothDraw, D + 4_100, '莊 3 點，補牌'],
  ] as const)('%s：補牌的牌背發出時說明', (_, d, at, text) => {
    expect(showOf(input(d), at - 1).draw).not.toBe(text);
    expect(showOf(input(d), at).draw).toBe(text);
  });

  it('補牌翻開後報新點數', () => {
    expect(showOf(input(playerDraws), D + 4_100).calls.P).toBe('閒 9 點');
    expect(showOf(input(bothDraw), D + 5_100).calls.B).toBe('莊 8 點');
  });
});

describe('瞇牌（§6.1）', () => {
  const r = lastReveal(playerDraws); // D + 3,800
  const bettor = (show: Partial<ShowState> = {}, over: Partial<ShowInput> = {}) =>
    input(playerDraws, { hasBet: true, show, ...over });

  it('有注的玩家：牌背發出時放大在中欄，牌位上先不放', () => {
    expect(showOf(bettor(), r - 701).squeeze).toBeNull();
    const v = showOf(bettor(), r - 700);
    expect(v.squeeze).toEqual({
      side: 'P',
      card: 3,
      state: 'offer',
      left: 700 + SHOW.SQUEEZE_LIMIT,
    });
    expect(v.cards.P).toHaveLength(2);
  });

  it('沒按：照常在翻牌時刻翻開', () => {
    expect(faceTime(bettor(), 4, D, D + 9_000)).toBe(r);
    expect(showOf(bettor(), r).squeeze).toBeNull();
  });

  it('翻牌時刻前按住：進入瞇牌，2.5 秒自動開', () => {
    const s = squeezeHold(bettor(), r - 200);
    const armed = bettor({ armedAt: s.armedAt });
    expect(s.armedAt).toBe(r - 200);
    expect(showOf(armed, r).squeeze).toEqual({ side: 'P', card: 3, state: 'peek', left: 2_500 });
    expect(showOf(armed, r + 1_000).squeeze?.left).toBe(1_500);
    expect(faceTime(armed, 4, D, D + 9_000)).toBe(r + SHOW.SQUEEZE_LIMIT);
  });

  it('掀到底或按「直接開」就開；翻牌時刻之前按「直接開」也不早於翻牌時刻', () => {
    const armed = (openAt: number) => bettor({ armedAt: r - 200, openAt });
    expect(squeezeOpen(bettor({ armedAt: r - 200 }), r + 700).openAt).toBe(r + 700);
    expect(faceTime(armed(r + 700), 4, D, D + 9_000)).toBe(r + 700);
    expect(faceTime(armed(r - 100), 4, D, D + 9_000)).toBe(r);
  });

  it('翻牌時刻之後才按、沒有注、快照帶來的局：都不瞇', () => {
    expect(squeezeHold(bettor(), r).armedAt).toBeNull();
    expect(squeezeHold(bettor(), r - 701).armedAt).toBeNull();
    const noBet = input(playerDraws, { hasBet: false });
    expect(squeezeHold(noBet, r - 200).armedAt).toBeNull();
    expect(showOf(noBet, r - 200).squeeze).toBeNull();
    const old = bettor({ live: false, armedAt: r - 200 });
    expect(showOf(old, r - 200).squeeze).toBeNull();
    expect(faceTime(old, 4, D, D + 9_000)).toBe(r);
  });

  it('四張的局沒有瞇牌；六張的局只瞇最後一張（莊的補牌）', () => {
    expect(squeezeHold(input(natural, { hasBet: true }), D + 2_500).armedAt).toBeNull();
    const six = input(bothDraw, { hasBet: true });
    expect(showOf(six, D + 3_500).squeeze).toBeNull();
    expect(showOf(six, D + 4_300).squeeze?.side).toBe('B');
  });

  it('瞇牌中，結算中與結果中的那張也還不翻開', () => {
    const armed = bettor({ armedAt: r - 200 }, { phase: 'result', resultUntilMs: r + 4_500 });
    const v = showOf(armed, r + 1_000);
    expect(v.squeeze?.state).toBe('peek');
    expect(faces(v, 'P')).toEqual([41, 27]);
    expect(v.step).toBe('none');
  });
});

describe('結果演出（§6.1）', () => {
  const S = dealUntil(natural) + 20; // 結果訊息到達
  const ended = (d: Dealt, show: Partial<ShowState>, until: number) =>
    input(d, { phase: 'result', resultUntilMs: until, show: { resultAt: S, ...show } });

  it('順序與時刻：勝方亮、收、派、飛向玩家、到了、演完', () => {
    const s = ended(natural, {}, S + 4_000);
    const at = (t: number): Step => showOf(s, t).step;
    expect(at(S - 1)).toBe('none');
    expect([0, 500, 1_100, 1_700, 2_200, 2_600].map((dt) => [at(S + dt - 1), at(S + dt)])).toEqual([
      ['none', 'win'],
      ['win', 'collect'],
      ['collect', 'payout'],
      ['payout', 'home'],
      ['home', 'land'],
      ['land', 'done'],
    ]);
    expect(showOf(s, S + 600)).toMatchObject({ step: 'collect', stepSince: 100, scale: 1 });
  });

  it('結算中還沒開始；結果訊息到了才開始', () => {
    expect(showOf(input(natural, { phase: 'settling' }), S + 5_000).step).toBe('none');
  });

  it('瞇牌開了 500 ms 後才開始；時間不夠就照比例壓縮', () => {
    const r = lastReveal(playerDraws);
    const until = dealUntil(playerDraws) + 20 + 4_000; // r + 4,520
    const s = input(playerDraws, {
      phase: 'result',
      hasBet: true,
      resultUntilMs: until,
      show: { resultAt: dealUntil(playerDraws) + 20, armedAt: r - 200 },
    });
    const start = r + SHOW.SQUEEZE_LIMIT + SHOW.SQUEEZE_SETTLE; // 自動開 + 500
    const k = (until - SHOW.END_MARGIN - start) / SHOW.STEP_DONE;
    expect(k).toBeGreaterThan(SHOW.MIN_SCALE);
    expect(showOf(s, start - 1).step).toBe('none');
    expect(showOf(s, start).step).toBe('win');
    expect(showOf(s, start + Math.ceil(SHOW.STEP_COLLECT * k)).step).toBe('collect');
    expect(showOf(s, start).scale).toBeCloseTo(k, 6);
    expect(showOf(s, until - SHOW.END_MARGIN).step).toBe('done');
  });

  it('壓縮到不足 0.35 倍就直接跳到最後', () => {
    const s = ended(natural, {}, S + 1_100);
    expect(showOf(s, S).step).toBe('done');
  });

  it('略過：直接跳到最後', () => {
    const s = ended(natural, {}, S + 4_000);
    const skipped = skipShow(s, S + 600);
    expect(skipped.skipAt).toBe(S + 600);
    expect(showOf({ ...s, show: skipped }, S + 600).step).toBe('done');
  });

  it('結果還沒開始時按略過不算（沒有東西可略過）', () => {
    expect(skipShow(input(natural), D + 2_000).skipAt).toBeNull();
  });

  it('快照帶來的局：結果中直接是最後狀態', () => {
    const s = input(natural, { phase: 'result', resultUntilMs: S + 4_000, show: { live: false } });
    expect(showOf(s, S).step).toBe('done');
  });

  it('結果訊息只記本局的，記一次', () => {
    const show = dealtLive('r');
    expect(resultArrived(show, 'other', S).resultAt).toBeNull();
    const once = resultArrived(show, 'r', S);
    expect(once.resultAt).toBe(S);
    expect(resultArrived(once, 'r', S + 50).resultAt).toBe(S);
    expect(resultArrived(noShow, 'r', S).resultAt).toBeNull();
  });

  it('atLeast 照步驟的順序', () => {
    expect(STEPS).toEqual(['none', 'win', 'collect', 'payout', 'home', 'land', 'done']);
    expect(atLeast('payout', 'collect')).toBe(true);
    expect(atLeast('collect', 'payout')).toBe(false);
  });
});

// ── 性質測試：隨機的牌與操作，伺服器的節奏。種子印在失敗訊息裡。

function lcg(seed: number): () => number {
  let x = seed >>> 0;
  return () => {
    x = (Math.imul(x, 1_664_525) + 1_013_904_223) >>> 0;
    return x / 2 ** 32;
  };
}

function randomCase(rnd: () => number): { s: ShowInput; resultAt: number } {
  const n = 4 + Math.floor(rnd() * 3);
  const sides: Side[] = ['P', 'B', 'P', 'B'];
  if (n === 5) sides.push(rnd() < 0.5 ? 'P' : 'B');
  if (n === 6) sides.push('P', 'B');
  const d = deal(sides.map((side) => [Math.floor(rnd() * 416), side] as [number, Side]));
  const r = lastReveal(d);
  const resultAt = dealUntil(d) + Math.floor(rnd() * 200);
  const maybe = (p: number, v: number): number | null => (rnd() < p ? v : null);
  const show: ShowState = {
    ...dealtLive('r'),
    live: rnd() < 0.85,
    armedAt: maybe(0.6, r - Math.floor(rnd() * 700)),
    openAt: maybe(0.5, r - 300 + Math.floor(rnd() * 3_500)),
    skipAt: maybe(0.3, resultAt + Math.floor(rnd() * 4_000)),
    resultAt,
  };
  return {
    s: { phase: 'dealing', dealt: d, show, hasBet: rnd() < 0.7, resultUntilMs: resultAt + 4_000 },
    resultAt,
  };
}

const phaseAt = (d: Dealt, resultAt: number, t: number): Phase =>
  t < dealUntil(d) ? 'dealing' : t < resultAt ? 'settling' : 'result';

/**
 * 一局要看的時刻：每個會換樣子的時刻（翻牌、瞇牌與略過的操作、結算、結果到達、下一局開始）和它的前一毫秒，
 * 加上從隨機位置起、每 150 毫秒一個的抽樣。
 */
function moments(s: ShowInput, resultAt: number, rnd: () => number): number[] {
  const d = s.dealt;
  if (d === null) throw new Error('沒有牌');
  const { armedAt, openAt, skipAt } = s.show;
  const edges = [...d.cards.map((c) => c.revealAtMs), dealUntil(d), resultAt, s.resultUntilMs];
  for (const at of [armedAt, openAt, skipAt]) if (at !== null) edges.push(at);
  const out = edges.flatMap((at) => [at - 1, at]);
  for (let at = D - 100 + Math.floor(rnd() * 150); at <= s.resultUntilMs; at += 150) out.push(at);
  return out;
}

/** 這一刻的畫面違反了哪幾條性質；都守住就是空的。 */
function broken(s: ShowInput, resultAt: number, t: number): string[] {
  const cards = s.dealt?.cards ?? [];
  const v = showOf(s, t);
  const out: string[] = [];
  for (const side of ['P', 'B'] as const) {
    const mine = cards.filter((c) => c.side === side);
    const open = v.cards[side].filter((c) => c.face);
    if (v.cards[side].some((c, i) => c.card !== mine[i]?.card)) out.push('牌沒有照發牌順序');
    if (v.cards[side].some((c, i) => c.face && t < (mine[i]?.revealAtMs ?? Infinity))) {
      out.push('牌面早於翻牌時刻');
    }
    const says = `${AREA_NAME[side]} ${String(handPoint(open.map((c) => c.card)))} 點`;
    if (v.calls[side] !== '' && v.calls[side] !== says) out.push('報點說了還沒翻開的牌');
    if (v.draw !== '' && open.length < 2) out.push('前四張還沒翻完就說誰補');
  }
  if (v.step !== 'none') {
    const open = [...v.cards.P, ...v.cards.B].filter((c) => c.face);
    if (open.length !== cards.length) out.push('結果演出開始了，牌還沒全部翻開');
    if (t < resultAt) out.push('結果演出早於結果訊息');
  }
  return out;
}

describe('性質：2,000 組隨機的局', () => {
  // 固定種子加一個隨機種子（失敗時標題印出種子，照它重跑）。
  const seeds = [1, 2, 3, (crypto.getRandomValues(new Uint32Array(1))[0] ?? 0) >>> 1];
  // 違規先收起來，一個種子只比一次：每個時刻都呼叫 expect 時，CI 的機器會超過 5 秒的上限。
  it.each(seeds)('種子 %d', (seed) => {
    const rnd = lcg(seed);
    const bad: string[] = [];
    for (let k = 0; k < 500; k++) {
      const { s: base, resultAt } = randomCase(rnd);
      const d = base.dealt;
      if (d === null) throw new Error('沒有牌');
      for (const t of moments(base, resultAt, rnd)) {
        const s = { ...base, phase: phaseAt(d, resultAt, t) };
        for (const why of broken(s, resultAt, t)) {
          bad.push(`第 ${String(k)} 局、時刻 D+${String(t - D)}：${why}`);
        }
      }
      const end = showOf({ ...base, phase: 'result' }, base.resultUntilMs);
      if (end.step !== 'done') bad.push(`第 ${String(k)} 局：下一局開始時還沒演完`);
    }
    expect(bad).toEqual([]);
  });
});
