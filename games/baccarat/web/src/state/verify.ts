// 玩家端驗算一局（game-rules §5.4）：用公開的種子在瀏覽器重算承諾、發牌、補牌、勝方與自己每一注的回報，逐項對照這局收到的事件。
// 規則照 game-rules §2–§5 另寫一份，不依賴伺服器的任何計算；SHA-256 用瀏覽器內建的 Web Crypto。
// 共用向量（games/baccarat/shared/testdata/deal_vectors.json）讓這裡和 Go 的 sim 逐位元相同。
import type { BetReturn, Dealt } from '../shared/domain';
import { fmt } from '../shared/format';
import type { Area } from '../shared/rules';
import { AREA_NAME, cardName, pointOf } from '../shared/rules';

const DECK = 8 * 52;
const POSITIONS = 6;
const STREAM_DEAL = 1;
const MASK64 = (1n << 64n) - 1n;

/** 一局的紀錄：牌桌收到的承諾、牌、勝方、種子與自己的注；驗算只用這些。 */
export interface RoundRecord {
  readonly roundId: string;
  /** 承諾 sha256(seed)，十六進位。 */
  readonly commit: string;
  /** 承諾在發牌之前就收到（押注前拿到）；中途加入、發牌後才進桌時是 false。 */
  readonly commitEarly: boolean;
  readonly dealt: Dealt | null;
  /** 公布的勝方；作廢的局是 null。 */
  readonly winner: Area | null;
  /** 公開的種子，十六進位；還沒公開是 null。 */
  readonly seed: string | null;
  readonly voided: boolean;
  /** 自己被接受的注（這局收到的）。 */
  readonly bets: readonly { readonly id: string; readonly area: Area; readonly amount: number }[];
  /** 伺服器送來的結算；沒押注或還沒收到是 null。 */
  readonly returns: readonly BetReturn[] | null;
}

export type VerifyKey = 'commit' | 'deal' | 'outcome' | 'settle';

export interface VerifyItem {
  readonly key: VerifyKey;
  readonly title: string;
  readonly ok: boolean;
  /** 一句話結論。 */
  readonly summary: string;
  /** 展開後的細節（重算的值與收到的值）。 */
  readonly details: readonly string[];
}

export interface VerifyReport {
  readonly roundId: string;
  readonly ok: boolean;
  readonly items: readonly VerifyItem[];
}

export function toHex(bytes: Uint8Array): string {
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

/** 十六進位轉位元組；不是偶數長度或含非十六進位字元時回空陣列（驗算會報長度不對）。 */
export function fromHex(hex: string): Uint8Array {
  if (hex.length % 2 !== 0 || !/^[0-9a-fA-F]*$/.test(hex)) return new Uint8Array(0);
  const out = new Uint8Array(hex.length / 2);
  for (let i = 0; i < out.length; i++) out[i] = Number.parseInt(hex.slice(i * 2, i * 2 + 2), 16);
  return out;
}

async function sha256(bytes: Uint8Array<ArrayBuffer>): Promise<Uint8Array> {
  return new Uint8Array(await crypto.subtle.digest('SHA-256', bytes));
}

/** 承諾 commit(seed) = SHA-256(seed)（§5.1）。 */
export async function commitOf(seed: Uint8Array): Promise<Uint8Array> {
  return sha256(Uint8Array.from(seed));
}

/** prf(seed, stream, counter) = 大端 uint64( SHA-256( seed[32] ‖ stream[1] ‖ counter[8, 大端] )[0..8] )（§5.1）。 */
export async function prf(seed: Uint8Array, stream: number, counter: bigint): Promise<bigint> {
  if (seed.length !== 32) throw new RangeError('種子要是 32 位元組');
  const input = new Uint8Array(41);
  input.set(seed, 0);
  input[32] = stream;
  new DataView(input.buffer).setBigUint64(33, counter & MASK64, false);
  const h = await sha256(input);
  return new DataView(h.buffer, h.byteOffset, 8).getBigUint64(0, false);
}

/** uniform(u, n) = (u × n) 的高 64 位元，[0, n) 的抽樣（§5.1）。 */
function uniform(u: bigint, n: number): number {
  return Number((u * BigInt(n)) >> 64n);
}

/** deal(seed)：八副牌部分 Fisher–Yates，只做前 6 個位置（§5.2）。 */
export async function deal(seed: Uint8Array): Promise<number[]> {
  const moved = new Map<number, number>(); // 被交換過的位置；其餘位置的牌就是自己的編號
  const at = (i: number): number => moved.get(i) ?? i;
  for (let i = 0; i < POSITIONS; i++) {
    const j = i + uniform(await prf(seed, STREAM_DEAL, BigInt(i)), DECK - i);
    const a = at(i);
    moved.set(i, at(j));
    moved.set(j, a);
  }
  return Array.from({ length: POSITIONS }, (_, i) => at(i));
}

export interface Hand {
  /** 閒、莊各自拿到的牌（依發牌位置）。 */
  readonly player: readonly number[];
  readonly banker: readonly number[];
  readonly playerPoint: number;
  readonly bankerPoint: number;
  readonly winner: Area;
}

const sumPoints = (cards: readonly number[]): number =>
  cards.reduce((n, c) => n + pointOf(c), 0) % 10;

/** 莊在閒補了 x 點之後要不要補（§3 第 4 條的表）。 */
function bankerDrawsAfter(b: number, x: number): boolean {
  if (b <= 2) return true;
  if (b === 3) return x !== 8;
  if (b === 4) return x >= 2 && x <= 7;
  if (b === 5) return x >= 4 && x <= 7;
  if (b === 6) return x === 6 || x === 7;
  return false;
}

/** 依發牌位置與補牌規則（§3）算出兩手牌與勝方。cards 是 deal 的 6 個位置。 */
export function play(cards: readonly number[]): Hand {
  const c = (i: number): number => cards[i] ?? 0;
  const player = [c(0), c(2)];
  const banker = [c(1), c(3)];
  const p = sumPoints(player);
  const b = sumPoints(banker);
  if (p < 8 && b < 8) {
    if (p <= 5) {
      player.push(c(4));
      if (bankerDrawsAfter(b, pointOf(c(4)))) banker.push(c(5));
    } else if (b <= 5) {
      banker.push(c(4));
    }
  }
  const playerPoint = sumPoints(player);
  const bankerPoint = sumPoints(banker);
  const winner: Area = playerPoint > bankerPoint ? 'P' : bankerPoint > playerPoint ? 'B' : 'T';
  return { player, banker, playerPoint, bankerPoint, winner };
}

/** 押 area 共 amount、winner 勝時拿回的積分（含本金，§4）。amount 是 20 的倍數，莊贏的 19/20 恰為整數。 */
export function returnOf(area: Area, amount: number, winner: Area): number {
  if (winner === 'T') return area === 'T' ? 9 * amount : amount;
  if (area !== winner) return 0;
  return area === 'P' ? 2 * amount : amount + (19 * amount) / 20;
}

/** 依發牌位置排出翻牌順序：閒、莊、閒、莊，再接補牌。 */
function revealOrder(hand: Hand): number[] {
  const out = [hand.player[0], hand.banker[0], hand.player[1], hand.banker[1]];
  if (hand.player.length === 3) out.push(hand.player[2], hand.banker[2]);
  else out.push(hand.banker[2]);
  return out.filter((c): c is number => c !== undefined);
}

const names = (cards: readonly number[]): string => cards.map(cardName).join(' ');

function checkCommit(seedOk: boolean, gotCommit: string, r: RoundRecord): VerifyItem {
  const ok = seedOk && gotCommit === r.commit.toLowerCase();
  const details = [
    `公開的種子：${r.seed ?? ''}`,
    `SHA-256(種子)：${seedOk ? gotCommit : '（種子不是 32 位元組，算不出來）'}`,
    `${r.commitEarly ? '押注前' : '進桌時'}收到的承諾：${r.commit}`,
  ];
  if (!r.commitEarly) {
    details.push('你是在發牌之後才進桌的：承諾不是押注前拿到的，這一項只能證明種子和承諾一致。');
  }
  // 結論只說證據撐得住的：發牌後才進桌時，承諾是發牌後才拿到的，證明不了收注之前就固定（L-816）。
  const when = r.commitEarly ? '開局時' : '進桌時';
  let summary = '公開的種子不是 32 位元組，無法驗算。';
  if (ok && r.commitEarly) {
    summary = 'SHA-256(公開的種子) 等於開局時收到的承諾：這局的牌在收注之前就固定了。';
  } else if (ok) {
    summary =
      'SHA-256(公開的種子) 等於你進桌時收到的承諾：種子沒有被換過。但你是發牌後才進桌的，承諾不是押注前拿到的，證明不了這局的牌在押注前就定好。';
  } else if (seedOk) {
    summary = `SHA-256(公開的種子) 和${when}收到的承諾不同：伺服器在這局中途換過種子。`;
  }
  return { key: 'commit', title: '種子和承諾一致', ok, summary, details };
}

function checkDeal(cards: readonly number[], hand: Hand, r: RoundRecord): VerifyItem {
  const order = revealOrder(hand);
  if (r.voided || r.dealt === null) {
    return {
      key: 'deal',
      title: '本來會發的牌',
      ok: true,
      summary: `這局作廢沒有開牌；用種子算出本來會發的牌：閒 ${names(hand.player)}，莊 ${names(hand.banker)}。`,
      details: [`發牌位置 0–5：${names(cards)}`],
    };
  }
  const shown = r.dealt.cards.map((c) => c.card);
  const bad = order.findIndex((c, i) => shown[i] !== c);
  const lengthOk = shown.length === order.length;
  const ok = bad < 0 && lengthOk;
  let summary = `畫面上翻開的 ${String(shown.length)} 張牌，和用種子重算的逐張相同。`;
  if (bad >= 0) {
    const got = shown[bad];
    summary = `第 ${String(bad + 1)} 張不同：畫面上是 ${got === undefined ? '（沒有）' : cardName(got)}，重算是 ${cardName(order[bad] ?? 0)}。`;
  } else if (!lengthOk) {
    summary = `張數不同：畫面上翻了 ${String(shown.length)} 張，照補牌規則應該是 ${String(order.length)} 張。`;
  }
  return {
    key: 'deal',
    title: '發牌',
    ok,
    summary,
    details: [
      `重算的翻牌順序：${names(order)}`,
      `畫面上的牌：${names(shown)}`,
      `發牌位置 0–5：${names(cards)}`,
    ],
  };
}

function checkOutcome(hand: Hand, r: RoundRecord): VerifyItem {
  const dealt = r.dealt;
  const winnerOk = r.winner === hand.winner && dealt?.winner === hand.winner;
  const pointsOk =
    dealt?.playerPoints === hand.playerPoint && dealt.bankerPoints === hand.bankerPoint;
  const ok = winnerOk && pointsOk;
  const want = `閒 ${String(hand.playerPoint)} 點、莊 ${String(hand.bankerPoint)} 點，${AREA_NAME[hand.winner]}${hand.winner === 'T' ? '局' : '勝'}`;
  const got = `閒 ${String(dealt?.playerPoints ?? '?')} 點、莊 ${String(dealt?.bankerPoints ?? '?')} 點，${r.winner === null ? '?' : AREA_NAME[r.winner] + (r.winner === 'T' ? '局' : '勝')}`;
  return {
    key: 'outcome',
    title: '補牌與勝方',
    ok,
    summary: ok
      ? `照補牌規則重算：${want}，和公布的相同。`
      : `照補牌規則重算是${want}；公布的是${got}。`,
    details: [`閒的牌：${names(hand.player)}`, `莊的牌：${names(hand.banker)}`],
  };
}

function checkSettle(hand: Hand, r: RoundRecord): VerifyItem {
  const returns = r.returns ?? [];
  if (r.bets.length === 0 && returns.length === 0) {
    return {
      key: 'settle',
      title: '你的結算',
      ok: true,
      summary: '這局你沒有押注，沒有結算要對。',
      details: [],
    };
  }
  const problems: string[] = [];
  const details: string[] = [];
  for (const b of returns) {
    const want = returnOf(b.area, b.amount, hand.winner);
    const line = `押${AREA_NAME[b.area]} ${fmt(b.amount)}：拿回 ${fmt(b.returned)}，重算 ${fmt(want)}`;
    details.push(line);
    if (want !== b.returned) problems.push(line);
  }
  // 自己押進去的每一注都要出現在結算裡，金額與區相同；斷線期間的局本機沒有注的紀錄，只核對伺服器列出的。
  for (const b of r.bets) {
    const got = returns.find((x) => x.betId === b.id);
    if (got === undefined)
      problems.push(`押${AREA_NAME[b.area]} ${fmt(b.amount)} 沒有出現在結算裡`);
    else if (got.area !== b.area || got.amount !== b.amount) {
      problems.push(
        `押${AREA_NAME[b.area]} ${fmt(b.amount)} 在結算裡變成${AREA_NAME[got.area]} ${fmt(got.amount)}`,
      );
    }
  }
  if (r.bets.length === 0)
    details.push('這局你不在線上時結算，本機沒有注的紀錄：只核對伺服器列出的注。');
  const staked = returns.reduce((n, b) => n + b.amount, 0);
  const back = returns.reduce((n, b) => n + b.returned, 0);
  const net = back - staked;
  return {
    key: 'settle',
    title: '你的結算',
    ok: problems.length === 0,
    summary:
      problems.length === 0
        ? `你的 ${String(returns.length)} 注照賠率重算都相同：押 ${fmt(staked)}，拿回 ${fmt(back)}（${net >= 0 ? '+' : '−'}${fmt(Math.abs(net))}）。`
        : `有 ${String(problems.length)} 處不同：${problems[0] ?? ''}`,
    details,
  };
}

/** 驗算一局；種子還沒公開時不該呼叫（畫面只列出有種子的局）。 */
export async function verifyRound(r: RoundRecord): Promise<VerifyReport> {
  const seed = fromHex(r.seed ?? '');
  const seedOk = seed.length === 32;
  const gotCommit = seedOk ? toHex(await commitOf(seed)) : '';
  const commit = checkCommit(seedOk, gotCommit, r);
  if (!seedOk) return { roundId: r.roundId, ok: false, items: [commit] };
  const cards = await deal(seed);
  const hand = play(cards);
  const items = r.voided
    ? [commit, checkDeal(cards, hand, r)]
    : [commit, checkDeal(cards, hand, r), checkOutcome(hand, r), checkSettle(hand, r)];
  return { roundId: r.roundId, ok: items.every((i) => i.ok), items };
}
