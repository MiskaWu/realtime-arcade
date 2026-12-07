// game-rules §12「我要驗牌」一級：以公開種子逐項重算，對照本局收到的事件。
// 只驗收到的部分（斷線期間的 tick 明列為未驗），失敗時指出哪一項、哪個 tick。
import type { RoundResultMsg } from '../shared/domain';
import { KINDS, Kind, NUM_KINDS, REFURB_FAKE_PPM, ROUND_TICKS, kindSpec } from '../shared/rules';
import { stateHash } from './hash';
import { buildMarket, priceAt } from './market';
import type { MirrorState } from './model';
import { commitOf, toHex } from './prf';
import { fakeValue, rollValue } from './roll';
import type { RoundLog } from './round-log';
import { inventoryValue, ranks } from './score';
import { spawnSchedule } from './spawn';

export type VerifyKey = 'commit' | 'market' | 'spawn' | 'roll' | 'refurb' | 'score';

export interface VerifyItem {
  readonly key: VerifyKey;
  readonly title: string;
  readonly ok: boolean;
  /** 一句話結論（使用者語言）。 */
  readonly summary: string;
  /** 展開後的細節。 */
  readonly details: readonly string[];
  /** 可捲動表格（第一列為表頭）。 */
  readonly table: readonly (readonly string[])[];
}

export interface VerifyInput {
  readonly seed: Uint8Array;
  readonly seedCommit: Uint8Array;
  readonly mySeat: number;
  readonly log: RoundLog;
  readonly result: RoundResultMsg;
  /** 收到 tick 1800 的 Frame 後的鏡像狀態；沒收到為 null。 */
  readonly finalState: MirrorState | null;
}

function kindName(kind: number): string {
  return KINDS[kind - 1]?.name ?? `未知(${String(kind)})`;
}

function coverage(have: number, total: number): string {
  return have === total
    ? `涵蓋全部 ${String(total)} 個 tick`
    : `收到 ${String(have)}/${String(total)} 個 tick（斷線期間的 ${String(total - have)} 個 tick 沒有資料，未驗）`;
}

function verifyCommit(seed: Uint8Array, commit: Uint8Array): VerifyItem {
  const got = toHex(commitOf(seed));
  const want = toHex(commit);
  const ok = seed.length === 32 && got === want;
  return {
    key: 'commit',
    title: '種子承諾',
    ok,
    summary: ok
      ? 'sha256(公開種子) 等於開局時收到的承諾：這一局的隨機結果在開局前就已鎖定。'
      : 'sha256(公開種子) 與開局承諾不同：伺服器在局中換過種子。',
    details: [`公開種子：${toHex(seed)}`, `sha256(種子)：${got}`, `開局承諾：${want}`],
    table: [],
  };
}

function verifyMarket(input: VerifyInput, curve: ReturnType<typeof buildMarket>): VerifyItem {
  const { log, result } = input;
  let checked = 0;
  let mismatches = 0;
  let first = '';
  for (let t = 0; t <= ROUND_TICKS; t++) {
    if (log.havePrice[t] !== 1) continue;
    checked++;
    for (let k = 0; k < NUM_KINDS; k++) {
      const got = log.prices[t * NUM_KINDS + k] ?? 0;
      const want = priceAt(curve, t, k + 1);
      if (got === want) continue;
      mismatches++;
      if (first === '') {
        first = `第 ${String(t)} tick 的${kindName(k + 1)}：收到 ${String(got)}，重算 ${String(want)}`;
      }
    }
  }
  let finalOk = true;
  for (let k = 0; k < NUM_KINDS; k++) {
    if ((result.finalPrices[k] ?? -1) !== priceAt(curve, ROUND_TICKS, k + 1)) finalOk = false;
  }
  // 行情新聞：事件在 start tick 的 Frame 發出。
  let newsBad = 0;
  for (const n of log.news) {
    const hit = curve.events.some(
      (e) =>
        e.start === n.tick && e.kind === n.kind && e.news === n.news && e.magnitude === n.magnitude,
    );
    if (!hit) newsBad++;
  }
  for (const e of curve.events) {
    if (log.haveEvents[e.start] !== 1) continue;
    if (!log.news.some((n) => n.tick === e.start && n.kind === e.kind)) newsBad++;
  }
  const ok = mismatches === 0 && finalOk && newsBad === 0 && checked > 0;
  const details = [
    coverage(checked, ROUND_TICKS + 1),
    `本局行情事件 ${String(curve.events.length)} 則：` +
      curve.events
        .map(
          (e) =>
            `第 ${String(e.start)} tick ${kindName(e.kind)}${e.news === 1 ? '原廠減產 +' : '砍單 −'}${(e.magnitude / 100).toFixed(2)}%`,
        )
        .join('；'),
    finalOk ? '結算行情與重算的第 1800 tick 相同。' : '結算行情與重算的第 1800 tick 不同。',
  ];
  if (first !== '') details.push(`第一處不符：${first}`);
  if (newsBad > 0) details.push(`有 ${String(newsBad)} 則行情新聞與重算不符或缺漏。`);
  return {
    key: 'market',
    title: '行情',
    ok,
    summary: ok
      ? `${String(checked)} 個 tick × 5 種零件的行情與重算曲線完全相同，差異 0 筆。`
      : `行情有 ${String(mismatches)} 筆與重算不同${first === '' ? '' : `，${first}`}。`,
    details,
    table: [],
  };
}

function verifySpawns(input: VerifyInput): VerifyItem {
  const { log, seed } = input;
  const schedule = spawnSchedule(seed);
  let bad = 0;
  let first = '';
  const received = new Set<number>();
  for (const s of log.spawns) {
    received.add(s.targetId);
    const want = schedule[s.targetId - 1];
    if (want?.tick === s.tick && want.kind === s.kind && want.pathId === s.pathId) continue;
    bad++;
    if (first === '') {
      first = `目標 #${String(s.targetId)}（第 ${String(s.tick)} tick）：收到 ${kindName(s.kind)}／路徑 ${String(s.pathId)}，重算 ${want === undefined ? '不存在' : `${kindName(want.kind)}／路徑 ${String(want.pathId)}`}`;
    }
  }
  // 生成在 tick s 的目標，隨 Frame{tick = s + 1} 送達。
  let missing = 0;
  let waves = 0;
  let bosses = 0;
  for (const s of schedule) {
    if (log.haveEvents[s.tick + 1] !== 1) continue;
    if (!received.has(s.targetId)) missing++;
  }
  for (let t = 0; t < ROUND_TICKS; t += 10) if (log.haveEvents[t + 1] === 1) waves++;
  for (const s of log.spawns) if (s.kind === Kind.GPUBoss) bosses++;
  const ok = bad === 0 && missing === 0 && log.spawns.length > 0;
  const details = [
    coverage(log.countReceived(log.haveEvents), ROUND_TICKS + 1),
    `整局排程共 ${String(schedule.length)} 隻目標；收到 ${String(log.spawns.length)} 則進場事件。`,
  ];
  if (first !== '') details.push(`第一處不符：${first}`);
  if (missing > 0) details.push(`有 ${String(missing)} 隻排程中的目標沒有收到進場事件。`);
  return {
    key: 'spawn',
    title: '生成',
    ok,
    summary: ok
      ? `${String(waves)} 波、${String(log.spawns.length)} 隻目標（含 Boss ${String(bosses)} 隻）全部吻合。`
      : `生成有 ${String(bad + missing)} 處與重算不符。`,
    details,
    table: [],
  };
}

function verifyRolls(input: VerifyInput): VerifyItem {
  const { log, seed, mySeat } = input;
  let bad = 0;
  let unknown = 0;
  let first = '';
  let mine = 0;
  const table: string[][] = [['子彈', '目標', '擲骰值', '門檻', '結果', '派彩', '吻合']];
  for (const h of log.hits) {
    if (h.kind === 0) {
      unknown++;
      continue;
    }
    const spec = kindSpec(h.kind);
    const r = rollValue(seed, h.bulletId);
    const killed = r < spec.killPPM;
    let payoutWant = 0;
    if (killed && h.kind !== Kind.Refurb) payoutWant = h.bet * spec.multiplier;
    if (killed && h.kind === Kind.Refurb && !h.fake) payoutWant = h.bet * spec.multiplier;
    const ok = killed === h.killed && payoutWant === h.payout;
    if (!ok) {
      bad++;
      if (first === '') {
        first = `子彈 #${String(h.bulletId)}（第 ${String(h.tick)} tick）：擲骰 ${String(r)}，門檻 ${String(spec.killPPM)}，收到${h.killed ? '擊殺' : '未擊殺'}／派彩 ${String(h.payout)}`;
      }
    }
    if (h.seat === mySeat) {
      mine++;
      table.push([
        `#${String(h.bulletId)}`,
        kindName(h.kind),
        String(r),
        String(spec.killPPM),
        h.killed ? (h.fake ? '擊殺（假貨）' : '擊殺') : '未擊殺',
        String(h.payout),
        ok ? '✔' : '✘',
      ]);
    }
  }
  const ok = bad === 0;
  const details = ['每次命中的擲骰值 = ppm(prf(ROLL, 子彈編號))；小於該目標的擊殺門檻就擊殺。'];
  if (unknown > 0)
    details.push(`有 ${String(unknown)} 次命中的目標不在紀錄中（斷線期間進場），未驗。`);
  if (first !== '') details.push(`第一處不符：${first}`);
  return {
    key: 'roll',
    title: '擲骰',
    ok,
    summary: ok
      ? `全房 ${String(log.hits.length - unknown)} 次命中（你的 ${String(mine)} 次）擲骰與派彩全部吻合。`
      : `有 ${String(bad)} 次命中的擲骰或派彩與重算不符。`,
    details,
    table,
  };
}

function verifyRefurb(input: VerifyInput): VerifyItem {
  const { log, seed } = input;
  const reveals = new Map<number, boolean>();
  for (const h of log.hits) if (h.killed && h.kind === Kind.Refurb) reveals.set(h.targetId, h.fake);
  let bad = 0;
  let count = 0;
  const table: string[][] = [['目標', '重算', '揭曉', '吻合']];
  for (const s of log.spawns) {
    if (s.kind !== Kind.Refurb) continue;
    count++;
    const fake = fakeValue(seed, s.targetId) < REFURB_FAKE_PPM;
    const revealed = reveals.get(s.targetId);
    const ok = revealed === undefined || revealed === fake;
    if (!ok) bad++;
    table.push([
      `#${String(s.targetId)}`,
      fake ? '假貨' : '真品',
      revealed === undefined ? '未擊殺' : revealed ? '假貨' : '真品',
      ok ? '✔' : '✘',
    ]);
  }
  for (const [id, fake] of reveals) {
    if (log.spawns.some((s) => s.targetId === id)) continue;
    count++;
    if (fakeValue(seed, id) < REFURB_FAKE_PPM !== fake) bad++;
  }
  return {
    key: 'refurb',
    title: '翻新貨',
    ok: bad === 0,
    summary:
      bad === 0
        ? `${String(count)} 隻翻新貨的真假重算全部吻合（被擊殺的 ${String(reveals.size)} 隻揭曉結果一致）。`
        : `有 ${String(bad)} 隻翻新貨的揭曉結果與重算不符。`,
    details: [
      '真假 = ppm(prf(FAKE, 目標編號)) < 200 000（20% 為假貨）；在被擊殺前對任何人都不可分辨。',
    ],
    table,
  };
}

function verifyScores(input: VerifyInput, curve: ReturnType<typeof buildMarket>): VerifyItem {
  const { result, finalState } = input;
  const finalPrices: number[] = [];
  for (let k = 1; k <= NUM_KINDS; k++) finalPrices.push(priceAt(curve, ROUND_TICKS, k));
  const expectedRanks = ranks(result.results);
  let bad = 0;
  const details: string[] = [];
  const table: string[][] = [['名次', '玩家', '籌碼', '庫存估值', '分數', '吻合']];
  for (const r of [...result.results].sort((a, b) => a.rank - b.rank)) {
    const iv = inventoryValue(r.inventory, finalPrices);
    let ok =
      iv === r.inventoryValue && r.chips + iv === r.score && expectedRanks[r.seat] === r.rank;
    const mirrored = finalState?.seats[r.seat];
    if (mirrored !== undefined) {
      const sameInv = mirrored.inventory.every((u, k) => u === (r.inventory[k] ?? 0));
      if (mirrored.chips !== r.chips || !sameInv) {
        ok = false;
        details.push(
          `座位 ${String(r.seat)}：結算籌碼 ${String(r.chips)}，本地鏡像 ${String(mirrored.chips)}${sameInv ? '' : '（庫存也不同）'}`,
        );
      }
    }
    if (!ok) bad++;
    table.push([
      String(r.rank),
      r.displayName,
      String(r.chips),
      `+${String(r.inventoryValue)}`,
      String(r.score),
      ok ? '✔' : '✘',
    ]);
  }
  let hashOk = true;
  if (finalState !== null) {
    const local = stateHash(finalState);
    hashOk = local === result.finalStateHash;
    details.push(
      hashOk
        ? `最終狀態雜湊一致：${local}`
        : `最終狀態雜湊不同：本地 ${local}，伺服器 ${result.finalStateHash}`,
    );
  } else {
    details.push('沒有收到第 1800 tick 的 Frame，無法比對最終狀態雜湊。');
  }
  const ok = bad === 0 && hashOk;
  return {
    key: 'score',
    title: '分數',
    ok,
    summary: ok
      ? '四位玩家的庫存估值、分數與名次逐人重算全部吻合。'
      : `分數有 ${String(bad + (hashOk ? 0 : 1))} 處與重算不符。`,
    details,
    table,
  };
}

/** 一級驗牌：回傳六項結果（承諾、行情、生成、擲骰、翻新貨、分數）。 */
export function verifyRound(input: VerifyInput): VerifyItem[] {
  const curve = buildMarket(input.seed);
  return [
    verifyCommit(input.seed, input.seedCommit),
    verifyMarket(input, curve),
    verifySpawns(input),
    verifyRolls(input),
    verifyRefurb(input),
    verifyScores(input, curve),
  ];
}
