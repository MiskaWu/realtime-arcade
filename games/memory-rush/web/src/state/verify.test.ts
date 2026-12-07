// 一級驗牌：誠實的一局全部通過；任何一處被竄改都要指出是哪一項。
import { describe, expect, it } from 'vitest';
import raw from '../../../shared/testdata/market_vectors.json';
import type { RoundResultMsg } from '../shared/domain';
import { Kind, NUM_KINDS, ROUND_TICKS, kindSpec } from '../shared/rules';
import { buildMarket, priceAt } from './market';
import { newMirrorState } from './model';
import type { MirrorState } from './model';
import { commitOf, fromHex } from './prf';
import { isFake, rollKills } from './roll';
import { RoundLog } from './round-log';
import { inventoryValue, ranks } from './score';
import { spawnSchedule } from './spawn';
import { verifyRound } from './verify';
import type { VerifyInput } from './verify';

const seed = fromHex((raw as unknown as { seed: string }[])[0]?.seed ?? '');

/** 依規則產生一局「誠實」的紀錄：座位 0 對每隻目標開一槍。 */
function honestRound(): VerifyInput {
  const curve = buildMarket(seed);
  const log = new RoundLog();
  for (let t = 0; t <= ROUND_TICKS; t++) {
    const p: number[] = [];
    for (let k = 1; k <= NUM_KINDS; k++) p.push(priceAt(curve, t, k));
    log.recordPrices(t, p);
    log.haveEvents[t] = 1;
  }
  for (const e of curve.events)
    log.news.push({ tick: e.start, news: e.news, kind: e.kind, magnitude: e.magnitude });
  const final: MirrorState = newMirrorState();
  const seat0 = final.seats[0];
  if (seat0 === undefined) throw new Error('no seat');
  let bulletId = 1;
  for (const s of spawnSchedule(seed)) {
    log.spawns.push({ targetId: s.targetId, tick: s.tick, kind: s.kind, pathId: s.pathId });
    log.targetKinds.set(s.targetId, s.kind);
    if (s.targetId % 3 !== 0) continue;
    const id = bulletId++;
    const bet = 1;
    const killed = rollKills(seed, id, s.kind);
    const fake = killed && s.kind === Kind.Refurb && isFake(seed, s.targetId);
    const payout = killed && !fake ? bet * kindSpec(s.kind).multiplier : 0;
    log.hits.push({
      tick: s.tick + 5,
      bulletId: id,
      targetId: s.targetId,
      kind: s.kind,
      seat: 0,
      bet,
      killed,
      fake,
      payout,
    });
    seat0.chips += payout - bet;
    if (killed && !fake) seat0.inventory[s.kind - 1] = (seat0.inventory[s.kind - 1] ?? 0) + bet;
  }
  const finalPrices: number[] = [];
  for (let k = 1; k <= NUM_KINDS; k++) finalPrices.push(priceAt(curve, ROUND_TICKS, k));
  const standings = final.seats.map((s, seat) => {
    const iv = inventoryValue(s.inventory, finalPrices);
    return { seat, chips: s.chips, score: s.chips + iv, iv, inventory: [...s.inventory] };
  });
  const r = ranks(standings);
  const result: RoundResultMsg = {
    matchId: 'm',
    seed,
    results: standings.map((s) => ({
      seat: s.seat,
      displayName: `p${String(s.seat)}`,
      isBot: s.seat > 0,
      chips: s.chips,
      inventory: s.inventory,
      inventoryValue: s.iv,
      score: s.score,
      rank: r[s.seat] ?? 0,
    })),
    finalPrices,
    finalStateHash: '',
    totalWagered: 0,
    totalPaidOut: 0,
  };
  return { seed, seedCommit: commitOf(seed), mySeat: 0, log, result, finalState: null };
}

function byKey(input: VerifyInput) {
  return Object.fromEntries(verifyRound(input).map((i) => [i.key, i]));
}

describe('一級驗牌', () => {
  it('誠實的一局六項全部通過', () => {
    const items = verifyRound(honestRound());
    expect(items.map((i) => i.key)).toEqual([
      'commit',
      'market',
      'spawn',
      'roll',
      'refurb',
      'score',
    ]);
    for (const i of items) expect(i.ok, `${i.key}：${i.summary}`).toBe(true);
    expect(items[3]?.table.length).toBeGreaterThan(1);
  });

  it('承諾不符', () => {
    const input = { ...honestRound(), seedCommit: new Uint8Array(32) };
    expect(byKey(input)['commit']?.ok).toBe(false);
  });

  it('某一 tick 的行情被改：指出 tick 與零件', () => {
    const input = honestRound();
    input.log.prices[777 * NUM_KINDS + 2] = 1;
    const item = byKey(input)['market'];
    expect(item?.ok).toBe(false);
    expect(item?.summary).toContain('第 777 tick 的SSD');
  });

  it('生成被改', () => {
    const input = honestRound();
    const s = input.log.spawns[10];
    if (s === undefined) throw new Error('no spawn');
    input.log.spawns[10] = { ...s, pathId: (s.pathId + 1) % 24 };
    expect(byKey(input)['spawn']?.ok).toBe(false);
  });

  it('擲骰結果被翻轉', () => {
    const input = honestRound();
    const h = input.log.hits[0];
    if (h === undefined) throw new Error('no hit');
    input.log.hits[0] = { ...h, killed: !h.killed };
    const item = byKey(input)['roll'];
    expect(item?.ok).toBe(false);
    expect(item?.summary).toContain('1 次');
  });

  it('翻新貨揭曉被改', () => {
    const input = honestRound();
    const i = input.log.hits.findIndex((h) => h.kind === Kind.Refurb && h.killed);
    const refurb = input.log.spawns.find((s) => s.kind === Kind.Refurb);
    if (refurb === undefined) throw new Error('本局沒有翻新貨');
    if (i >= 0) {
      const h = input.log.hits[i];
      if (h !== undefined) input.log.hits[i] = { ...h, fake: !h.fake };
    } else {
      input.log.hits.push({
        tick: refurb.tick + 1,
        bulletId: 9999,
        targetId: refurb.targetId,
        kind: Kind.Refurb,
        seat: 1,
        bet: 1,
        killed: true,
        fake: !isFake(seed, refurb.targetId),
        payout: 0,
      });
    }
    expect(byKey(input)['refurb']?.ok).toBe(false);
  });

  it('分數被改', () => {
    const input = honestRound();
    const r0 = input.result.results[0];
    if (r0 === undefined) throw new Error('no result');
    const results = [{ ...r0, score: r0.score + 1 }, ...input.result.results.slice(1)];
    expect(byKey({ ...input, result: { ...input.result, results } })['score']?.ok).toBe(false);
  });

  it('只收到部分 tick 時明列涵蓋範圍', () => {
    const input = honestRound();
    input.log.havePrice.fill(0, 0, 100);
    const item = byKey(input)['market'];
    expect(item?.ok).toBe(true);
    expect(item?.details[0]).toContain('收到 1701/1801');
  });
});
