// 驗算面板（game-rules §9）：以揭露的伺服器種子在瀏覽器重算一局，和局紀錄逐欄比對。純函式，不碰 DOM。
// 亂數、承諾與停點照 §4；版本雜湊照 engine.md §3.6；判獎照 engine.md §5.3（固定線）、§5.4（路數）；連消照 §5.7。
// 和伺服器的 internal/fair 是兩份實作，verify.test.ts 用數學規格的測試向量逐位核對兩邊相同。
import { sha256 } from '@noble/hashes/sha2.js';
import { hits } from '../shared/cascade';
import type {
  Cascade,
  Evaluation,
  Feature,
  HistoryEntry,
  MeterParams,
  Round,
  SubRound,
  TitleView,
  VersionData,
  Win,
} from '../shared/domain';
import { meterDrops, meterNext, meterOf } from '../shared/meter';

/** 這一版前端認得的規則版本（game-rules 開頭的 rules_version）。 */
const RULES_VERSION = 1;
/** SymbolInfo.pays 從幾連開始。 */
const PAY_FROM = 3;
/** 一局最多抽幾次（§4：draw < 2^16）。 */
const DRAW_BUDGET = 1 << 16;
const TWO64 = 1n << 64n;
const CLIENT_SEED = /^[0-9A-Za-z_-]{1,64}$/;
const HEX32 = /^[0-9a-f]{64}$/;
const enc = new TextEncoder();

const toHex = (b: Uint8Array): string =>
  Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');

/** 64 個小寫十六進位字元轉 32 位元組；格式不對是 null。 */
function bytes32(hex: string): Uint8Array | null {
  if (!HEX32.test(hex)) return null;
  const out = new Uint8Array(32);
  for (let i = 0; i < 32; i++) out[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
  return out;
}

function concat(...parts: Uint8Array[]): Uint8Array {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) {
    out.set(p, at);
    at += p.length;
  }
  return out;
}

/** 機制的標準參數（engine.md §3.6、§5.3、§5.4）。 */
function mechanic(e: Evaluation): string {
  if (e.kind === 'ways') return `ways;min_count=${e.minCount};units=${e.units}`;
  return `lines;min_count=${e.minCount};lines=${e.lines.map((l) => l.join(',')).join('/')}`;
}

type ByKind = { [K in Feature['kind']]: Extract<Feature, { kind: K }> };

/**
 * 每一種追加流程在驗算上的宣告：標準參數（engine.md §5.6–§5.8，進版本雜湊），以及面板會不會重算這一種。
 * 新的追加流程要在這裡加一列，型別擋住漏寫；不會重算的，紀錄頁明說還不支援，不顯示會誤導的「不符」（game-rules §12.5）。
 */
const FEATURES: {
  readonly [K in Feature['kind']]: { canonical(f: ByKind[K]): string; replays: boolean };
} = {
  'hold-respin': {
    canonical: (f) =>
      `hold-respin;symbol=${f.symbol};trigger=${f.trigger};respins=${f.respins};odds=${f.odds};values=${f.values.join(',')};full=${f.full}`,
    replays: false,
  },
  // 連消不抽亂數，照停點重算每一次掉落（第四款驗收 G11）
  cascade: {
    canonical: (f) => `cascade;ladder=${f.ladder.join(',')};max_drops=${f.maxDrops}`,
    replays: true,
  },
  meter: {
    canonical: (f) => `meter;symbol=${f.symbol};cells=${f.cells};value=${f.value}`,
    replays: true,
  },
};

/** 追加流程的機制那一行（kind 與 f 一起傳，型別才對得上 FEATURES 的那一列）。 */
function featureLine<K extends Feature['kind']>(kind: K, f: ByKind[K]): string {
  return FEATURES[kind].canonical(f);
}

/** 版本雜湊的標準文字（engine.md §3.6）。 */
function canonicalText(t: TitleView, v: VersionData): string {
  const out = ['slots.title/v1', `id=${t.id}`, `grid=${t.reels}x${t.rows}`];
  for (const s of t.symbols) out.push(`symbol=${s.code},${s.id},${s.kind}`);
  out.push(`mechanic=${mechanic(t.evaluation)}`);
  // 追加流程的機制排在判獎之後（title.yaml 的 mechanics 照這個順序，資料檔的驗證擋住別的順序）
  if (t.feature !== undefined) out.push(`mechanic=${featureLine(t.feature.kind, t.feature)}`);
  for (const s of t.symbols) {
    s.pays.forEach((p, i) => {
      if (p !== 0) out.push(`pay=${s.id},${i + PAY_FROM},${p}`);
    });
  }
  out.push(`version=${v.id};rtp=${v.rtp}`);
  v.strips.forEach((s, i) => out.push(`strip=${i + 1},${s}`));
  return out.map((l) => `${l}\n`).join('');
}

/** 版本雜湊，64 個小寫十六進位字元。 */
export function versionHash(t: TitleView, v: VersionData): string {
  return toHex(sha256(enc.encode(canonicalText(t, v))));
}

const byHash = new WeakMap<TitleView, ReadonlyMap<string, VersionData>>();

/** 依版本雜湊找回前端套件裡那一版的資料（§9 第 3 步）。 */
function findVersion(t: TitleView, hash: string): VersionData | undefined {
  let m = byHash.get(t);
  if (m === undefined) {
    m = new Map(t.versions.map((v) => [versionHash(t, v), v]));
    byHash.set(t, m);
  }
  return m.get(hash);
}

/** 承諾 = SHA-256("slots/commit/v1" ‖ server_seed ‖ 版本雜湊的 32 位元組 ‖ rules_version 4 位元組大端)（§4）。 */
export function commitOf(serverSeed: string, hash: string, rulesVersion: number): string {
  const seed = bytes32(serverSeed);
  const vh = bytes32(hash);
  if (seed === null || vh === null) return '';
  const rv = new Uint8Array(4);
  new DataView(rv.buffer).setUint32(0, rulesVersion >>> 0, false);
  return toHex(sha256(concat(enc.encode('slots/commit/v1'), seed, vh, rv)));
}

/** 金鑰 K = SHA-256("slots/v1" ‖ server_seed ‖ client_seed)（§4）。 */
export function keyOf(serverSeed: string, clientSeed: string): string {
  const seed = bytes32(serverSeed);
  if (seed === null) return '';
  return toHex(sha256(concat(enc.encode('slots/v1'), seed, enc.encode(clientSeed))));
}

/** prf(K, 1, nonce × 2^16 + draw)：SHA-256 的前 8 位元組，大端（§4）。 */
function prf(k: Uint8Array, counter: bigint): bigint {
  const input = new Uint8Array(41);
  input.set(k, 0);
  input[32] = 1; // stream = REEL
  const view = new DataView(input.buffer);
  view.setBigUint64(33, counter, false);
  const h = sha256(input);
  return new DataView(h.buffer, h.byteOffset, 8).getBigUint64(0, false);
}

/** 拒絕取樣的一次：u 落在 [0, 2^64 − (2^64 mod n)) 就回傳 u mod n，否則 null（丟掉重抽）。 */
export function accept(u: bigint, n: number): number | null {
  const rem = TWO64 % BigInt(n);
  if (rem !== 0n && u >= TWO64 - rem) return null;
  return Number(u % BigInt(n));
}

/** 重算的一局。 */
export interface Replay {
  readonly stops: readonly number[];
  readonly window: readonly string[];
  readonly wins: readonly Win[];
  /** 追加流程的每一轉；連消是每一次掉落。 */
  readonly subs: readonly SubRound[];
  readonly totalWin: number;
}

/** 以金鑰 K（十六進位）、序號與線注重算一局：停點、盤面、贏分（§4、engine.md §6）。 */
export function replay(
  t: TitleView,
  v: VersionData,
  key: string,
  nonce: number,
  lineBet: number,
): Replay {
  const k = bytes32(key);
  if (k === null) throw new RangeError('K 要是 64 個十六進位字元');
  let draw = 0;
  const byCode = new Map(t.symbols.map((s) => [s.code, s.id]));
  const stops: number[] = [];
  const window: string[] = [];
  for (const strip of v.strips) {
    const cells = strip.split(' ');
    let stop: number | null = null;
    while (stop === null) {
      if (draw >= DRAW_BUDGET) throw new RangeError('抽樣次數用完');
      stop = accept(prf(k, BigInt(nonce) * 65536n + BigInt(draw)), cells.length);
      draw++;
    }
    stops.push(stop);
    for (let row = 0; row < t.rows; row++) {
      window.push(byCode.get(cells[(stop + row) % cells.length] ?? '') ?? '');
    }
  }
  const wins = judge(t, window).map((w) => ({ ...w, amount: w.multiplier * lineBet }));
  const f = t.feature;
  const subs = f?.kind === 'cascade' ? drops(t, f, v.strips, stops, window, lineBet) : [];
  const sum = (ws: readonly Win[]): number => ws.reduce((a, w) => a + w.amount, 0);
  return {
    stops,
    window,
    wins,
    subs,
    totalWin: sum(wins) + subs.reduce((a, s) => a + sum(s.wins), 0),
  };
}

/**
 * 連消（engine.md §5.7）：不抽亂數。中獎的格子消除，同一輪上方的往下掉；消掉 g 格的那一輪，最上面那格的位置往前挪 g
 * （取餘數），新的 g 格是輪帶上從那裡起的連續 g 格。第 k 次掉落的贏分乘倍數軌的 min(k, 長度 − 1) 格；
 * 掉到 max_drops 那次照付、不再消除。
 */
function drops(
  t: TitleView,
  f: Cascade,
  strips: readonly string[],
  stops: readonly number[],
  base: readonly string[],
  lineBet: number,
): SubRound[] {
  const byCode = new Map(t.symbols.map((s) => [s.code, s.id]));
  const wild = new Set(t.symbols.filter((s) => s.kind === 'wild').map((s) => s.id));
  const cells = strips.map((s) => s.split(' '));
  const top = [...stops];
  const window = [...base];
  let wins = judge(t, window);
  const out: SubRound[] = [];
  for (let k = 1; k <= f.maxDrops && wins.length > 0; k++) {
    const gone = new Set(hits(t, wild, window, wins));
    cells.forEach((strip, reel) => {
      const from = reel * t.rows;
      const keep = window.slice(from, from + t.rows).filter((_, row) => !gone.has(from + row));
      const g = t.rows - keep.length;
      if (g === 0) return;
      const n = strip.length;
      const at = ((((top[reel] ?? 0) - g) % n) + n) % n;
      top[reel] = at;
      const fresh = Array.from(
        { length: g },
        (_, j) => byCode.get(strip[(at + j) % n] ?? '') ?? '',
      );
      window.splice(from, t.rows, ...fresh, ...keep);
    });
    wins = judge(t, window);
    const m = f.ladder[Math.min(k, f.ladder.length - 1)] ?? 1;
    out.push({
      index: k,
      stops: [...top],
      window: [...window],
      wins: wins.map((w) => ({
        ...w,
        multiplier: w.multiplier * m,
        amount: w.multiplier * m * lineBet,
      })),
      values: [],
    });
  }
  return out;
}

/** 判獎，贏分先填 0（線注由呼叫端乘）。說明頁的連消圖解也用它算，圖和實際判獎不會岔開。 */
export function judge(t: TitleView, window: readonly string[]): Win[] {
  const wild = t.symbols.find((s) => s.kind === 'wild')?.id ?? null;
  const pay = (id: string | null, n: number): number => {
    const s = t.symbols.find((x) => x.id === id);
    if (s === undefined || s.kind === 'scatter' || n < PAY_FROM) return 0;
    return s.pays[n - PAY_FROM] ?? 0;
  };
  const ev = t.evaluation;
  const out: Win[] = [];
  if (ev.kind === 'lines') {
    ev.lines.forEach((line, i) => {
      const cells = line.map((row, reel) => window[reel * t.rows + row] ?? '');
      let wilds = 0;
      while (wilds < cells.length && cells[wilds] === wild) wilds++;
      let symbol: string;
      let count: number;
      let p: number;
      if (wilds === cells.length) {
        [symbol, count, p] = [wild ?? '', wilds, pay(wild, wilds)];
      } else {
        const x = cells[wilds] ?? '';
        let n = wilds + 1;
        while (n < cells.length && (cells[n] === x || cells[n] === wild)) n++;
        const w = pay(wild, wilds);
        const sp = n < ev.minCount ? 0 : pay(x, n);
        // 兩者取大；同分記 wild（engine.md §5.3 第 3 步）
        [symbol, count, p] = w < sp || w === 0 ? [x, n, sp] : [wild ?? '', wilds, w];
      }
      if (p > 0) out.push({ line: i + 1, symbol, count, multiplier: p, amount: 0 });
    });
    return out;
  }
  for (const s of t.symbols) {
    if (s.kind !== 'normal') continue;
    let ways = 1;
    let n = 0;
    for (let reel = 0; reel < t.reels; reel++) {
      const k = window
        .slice(reel * t.rows, (reel + 1) * t.rows)
        .filter((id) => id === s.id || id === wild).length;
      if (k === 0) break;
      ways *= k;
      n++;
    }
    const p = pay(s.id, n);
    if (n >= ev.minCount && p > 0) {
      out.push({ line: 0, symbol: s.id, count: n, multiplier: p * ways, amount: 0 });
    }
  }
  return out;
}

/** 總押注是線注的幾倍：線數或路數機制的 units。 */
function betUnits(t: TitleView): number {
  return t.evaluation.kind === 'lines' ? t.evaluation.lines.length : t.evaluation.units;
}

// ───────────── 整局驗算 ─────────────

/** 這個面板會不會重算這一款：沒有追加流程，或追加流程宣告了會重算（鎖定重轉還沒做，第三款驗收 G11；連消與收集條會）。 */
export function verifiable(t: TitleView): boolean {
  return t.feature === undefined || FEATURES[t.feature.kind].replays;
}

/** §9 的步驟：承諾、開獎亂數、款式資料、結果、序號、玩家種子、餘額，收集條的款式再加前後局（§9.4 第 8 步）。 */
export type StepKey =
  'commit' | 'draw' | 'data' | 'result' | 'nonce' | 'seed' | 'balance' | 'chain';

/** 第 8 步：鏈的第一局記的上一局不在紀錄頁上（§9.4）。 */
export const CHAIN_UNKNOWN = '這一局之前的收集條驗不到';

/** 這個瀏覽器知道的一期：承諾與送出的玩家種子（State 的 knownSeeds）。 */
export interface KnownSeed {
  readonly commit: string;
  readonly clientSeed: string;
}

/** 一個不一致的欄位：紀錄上寫的與重算的。欄位名和伺服器的 fair.Verify 相同。 */
export interface Diff {
  readonly field: string;
  readonly recorded: string;
  readonly computed: string;
}

export interface Step {
  readonly key: StepKey;
  readonly ok: boolean;
  readonly diffs: readonly Diff[];
  /** 給畫面的一句補充（例如重算出的值、只核對了哪幾局）；沒有是空字串。 */
  readonly note: string;
}

export interface Verdict {
  readonly ok: boolean;
  readonly steps: readonly Step[];
  /** 這個瀏覽器記得這一期送出的玩家種子（第 6 步核對到了）；沒有這一期的紀錄時，總結論要說這一點驗不到。 */
  readonly sentSeedKnown: boolean;
}

class Diffs {
  readonly list: Diff[] = [];
  /** 不同就記下；回傳是否相同。 */
  eq(field: string, recorded: string | number, computed: string | number): boolean {
    if (recorded === computed) return true;
    this.list.push({ field, recorded: String(recorded), computed: String(computed) });
    return false;
  }
  each(
    field: string,
    recorded: readonly (string | number)[],
    computed: readonly (string | number)[],
  ): void {
    if (!this.eq(field, `${recorded.length} 個`, `${computed.length} 個`)) return;
    computed.forEach((c, i) => this.eq(`${field}[${i}]`, recorded[i] ?? '', c));
  }
}

const step = (key: StepKey, d: Diffs, note = '', ok = d.list.length === 0): Step => ({
  key,
  ok,
  diffs: d.list,
  note,
});

/**
 * 驗算一局（game-rules §9）。種子期還沒結束、伺服器種子還沒揭露時回傳 null。
 * page 是同一次讀到的紀錄頁（由新到舊），limit 是那次要求的筆數：第 5 步用它判斷更早的局是不是超出紀錄頁。
 * known 是這一頁知道的各期送出的玩家種子：第 6 步遇到同一期就比。
 */
export function verify(
  t: TitleView,
  e: HistoryEntry,
  page: readonly HistoryEntry[],
  limit: number,
  known: readonly KnownSeed[],
): Verdict | null {
  if (e.serverSeed === '') return null;
  const r = e.round;
  const epoch = page
    .map((x) => x.round)
    .filter((x) => x.commit === r.commit && x.roundId !== r.roundId);
  const steps = [
    checkCommit(e.serverSeed, r, epoch),
    ...checkDraw(t, e.serverSeed, r),
    checkNonce(r, epoch, page.length < limit),
    checkSeed(r, epoch, known),
    checkBalance(t, r),
    ...(meterOf(t) === null ? [] : [checkChain(r, page)]),
  ];
  // 依 §9 的順序排：承諾、亂數、款式資料、結果、序號、玩家種子、餘額、前後局
  const order: StepKey[] = [
    'commit',
    'draw',
    'data',
    'result',
    'nonce',
    'seed',
    'balance',
    'chain',
  ];
  steps.sort((a, b) => order.indexOf(a.key) - order.indexOf(b.key));
  return {
    ok: steps.every((s) => s.ok),
    steps,
    sentSeedKnown: known.some((k) => k.commit === r.commit),
  };
}

/** 第 1 步：揭露的伺服器種子算出的承諾等於紀錄的；同一期每一局的版本雜湊與 rules_version 都相同。 */
function checkCommit(serverSeed: string, r: Round, epoch: readonly Round[]): Step {
  const d = new Diffs();
  if (bytes32(serverSeed) === null) {
    d.eq('server_seed', serverSeed, '64 個小寫十六進位字元');
    return step('commit', d);
  }
  d.eq(
    'commit',
    r.commit,
    commitOf(serverSeed, r.versionHash, r.rulesVersion) || '（版本雜湊格式不對，算不出來）',
  );
  for (const x of epoch) {
    d.eq(`rounds[${x.roundId}].version_hash`, x.versionHash, r.versionHash);
    d.eq(`rounds[${x.roundId}].rules_version`, x.rulesVersion, r.rulesVersion);
  }
  return step('commit', d);
}

/** 第 2–4 步：規則版本與玩家種子、款式資料與版本雜湊、停點盤面與贏分。 */
function checkDraw(t: TitleView, serverSeed: string, r: Round): Step[] {
  const draw = new Diffs();
  draw.eq('rules_version', r.rulesVersion, RULES_VERSION);
  if (!CLIENT_SEED.test(r.clientSeed))
    draw.eq('client_seed', r.clientSeed, '1–64 個 [0-9A-Za-z_-]');
  const key = keyOf(serverSeed, r.clientSeed);

  const data = new Diffs();
  const v = findVersion(t, r.versionHash);
  if (v === undefined) data.eq('version_hash', r.versionHash, '前端套件裡沒有這一版');
  else {
    data.eq('title_id', r.titleId, t.id);
    data.eq('version_id', r.versionId, v.id);
  }

  const result = new Diffs();
  const computable = draw.list.length === 0 && v !== undefined && key !== '';
  if (computable) {
    const got = replay(t, v, key, r.nonce, r.lineBet);
    result.each('stops', r.stops, got.stops);
    result.each('window', r.window, got.window);
    eachWin(result, 'wins', r.wins, got.wins);
    // 子局的數目由基本局的盤面決定（欄位名與伺服器的 fair.Verify 相同）
    if (result.eq('subs', `${r.subs.length} 轉`, `${got.subs.length} 轉`)) {
      got.subs.forEach((s, i) => {
        const rs = r.subs[i];
        if (rs === undefined) return;
        const at = `subs[${i}].`;
        result.eq(`${at}index`, rs.index, s.index);
        result.each(`${at}stops`, rs.stops, s.stops);
        result.each(`${at}window`, rs.window, s.window);
        eachWin(result, `${at}wins`, rs.wins, s.wins);
      });
    }
    const p = meterOf(t);
    const paid = p === null ? 0 : checkMeter(result, p, r, got.window);
    // 總贏分 = 判獎贏分（連消含每一次掉落，§9.3）+ 收集條付出（§9.4）
    result.eq('total_win', r.totalWin, got.totalWin + paid);
  }
  return [
    step('draw', draw, key === '' ? '' : `K = ${key}`),
    step('data', data, v === undefined ? '' : `${v.id}（理論回報率 ${v.rtp}）`),
    step(
      'result',
      result,
      computable ? '' : '前面的步驟不成立，無法重算',
      computable && result.list.length === 0,
    ),
  ];
}

/**
 * 第 4 步裡的收集條（§9.4）：花蜜數等於重算盤面上的收集符號格數；局後與付出照 engine.md §5.8 從局前、重算的花蜜數與線注算。
 * 回傳重算的付出（總贏分要加上它）。欄位名照協定（Round 的 meter_*）。
 */
function checkMeter(d: Diffs, p: MeterParams, r: Round, window: readonly string[]): number {
  const m = r.meter;
  if (m === undefined) {
    d.eq('meter', '沒有', '有收集條');
    return 0;
  }
  const drops = meterDrops(p, window);
  const next = meterNext(p, m.before, drops, r.lineBet);
  d.eq('meter_drops', m.drops, drops);
  d.eq('meter_after.cells', m.after.cells, next.cells);
  d.eq('meter_after.banked', m.after.banked, next.banked);
  d.eq('meter_after.last_round_id', m.after.lastRoundId, r.roundId);
  d.eq('meter_paid', m.paid, next.paid);
  return next.paid;
}

/**
 * 第 8 步（§9.4）：紀錄頁上照結算順序的前一局，局後就是這一局的局前，這一局記的上一局局號也是它。
 * 記的上一局是空的（第一次玩）時局前必須是 0 格、0 積分；記的上一局不在紀錄頁上時驗不到。
 */
function checkChain(r: Round, page: readonly HistoryEntry[]): Step {
  const d = new Diffs();
  const m = r.meter;
  if (m === undefined) return step('chain', d, '沒有收集條的欄位，見停點、盤面與贏分', false);
  const at = page.findIndex((x) => x.round.roundId === r.roundId);
  const prev = at < 0 ? undefined : page[at + 1]?.round;
  const last = m.before.lastRoundId;
  if (last === '') {
    d.eq('meter_before.cells', m.before.cells, 0);
    d.eq('meter_before.banked', m.before.banked, 0);
    if (prev !== undefined) d.eq('meter_before.last_round_id', '（空的）', prev.roundId);
    return step('chain', d);
  }
  if (prev === undefined) return step('chain', d, CHAIN_UNKNOWN);
  d.eq('meter_before.last_round_id', last, prev.roundId);
  d.eq('meter_before.cells', m.before.cells, prev.meter?.after.cells ?? '（沒有）');
  d.eq('meter_before.banked', m.before.banked, prev.meter?.after.banked ?? '（沒有）');
  return step('chain', d, d.list.length === 0 ? `和前一局（${prev.roundId}）的局後相同` : '');
}

/** 逐筆比對中獎（連消每一次掉落的中獎用它）：筆數不同就只報筆數。 */
function eachWin(
  d: Diffs,
  field: string,
  recorded: readonly Win[],
  computed: readonly Win[],
): void {
  if (!d.eq(field, `${recorded.length} 筆`, `${computed.length} 筆`)) return;
  computed.forEach((w, i) => {
    const rw = recorded[i];
    if (rw === undefined) return;
    for (const f of ['line', 'symbol', 'count', 'multiplier', 'amount'] as const) {
      d.eq(`${field}[${i}].${f}`, rw[f], w[f]);
    }
  });
}

/** 第 5 步：同一期的局序號連續。紀錄頁沒滿時，最早的一局一定是序號 0。 */
function checkNonce(r: Round, epoch: readonly Round[], complete: boolean): Step {
  const d = new Diffs();
  const nonces = [r.nonce, ...epoch.map((x) => x.nonce)].sort((a, b) => a - b);
  const first = nonces[0] ?? 0;
  const last = nonces.at(-1) ?? 0;
  for (let i = 1; i < nonces.length; i++) {
    const prev = nonces[i - 1] ?? 0;
    const cur = nonces[i] ?? 0;
    if (cur !== prev + 1) {
      d.eq('nonce', `${prev} 之後是 ${cur}`, `${prev} 之後是 ${prev + 1}`);
      break;
    }
  }
  if (d.list.length === 0 && complete && first !== 0) d.eq('nonce', `最早是 ${first}`, '最早是 0');
  const seen = `這一期看得到 ${nonces.length} 局，序號 ${first}–${last}`;
  const note = complete || first === 0 ? seen : `${seen}；更早的局超出紀錄頁，沒有核對`;
  return step('nonce', d, note);
}

/**
 * 第 6 步：同一期每一局的玩家種子都相同；這個瀏覽器記得這一期時，還要等於送出的。
 * 第一版只記得這一期、上一期與換種子紀錄（§2.4），更早的期只核對同一期的局。
 * 同一個承諾記得幾個送出的值時，等於其中一個就算：承諾一樣的兩期分不出局是哪一期的（正式環境的承諾不重複，
 * L4 的固定伺服器種子讓每一期都一樣），兩個都是這個瀏覽器送出的。
 */
function checkSeed(r: Round, epoch: readonly Round[], known: readonly KnownSeed[]): Step {
  const d = new Diffs();
  for (const x of epoch) d.eq(`rounds[${x.roundId}].client_seed`, x.clientSeed, r.clientSeed);
  const same = known.filter((k) => k.commit === r.commit);
  const sent = same.find((k) => k.clientSeed === r.clientSeed) ?? same[0];
  if (sent !== undefined) d.eq('sent.client_seed', r.clientSeed, sent.clientSeed);
  const note =
    sent === undefined
      ? '這個瀏覽器沒有這一期的紀錄，只核對同一期的局都相同'
      : '和這個瀏覽器送出的玩家種子相同';
  return step('seed', d, d.list.length === 0 ? note : '');
}

/**
 * 第 7 步：總押注等於線注 × 押注單位，結算前後餘額的差等於總贏分減總押注。
 * 「紀錄的線注等於送出時的線注」第一版不核對：沒有送出過的局（§2.4）。
 */
function checkBalance(t: TitleView, r: Round): Step {
  const d = new Diffs();
  d.eq('total_bet', r.totalBet, r.lineBet * betUnits(t));
  d.eq('balance_after', r.balanceAfter, r.balanceBefore - r.totalBet + r.totalWin);
  return step('balance', d);
}
