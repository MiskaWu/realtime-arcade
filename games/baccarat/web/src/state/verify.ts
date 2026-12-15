// 玩家端驗算一局（game-rules §5.4）：用公開的種子在瀏覽器重算承諾、發牌、補牌、勝方與自己每一注的回報，逐項對照這局收到的事件。
// 規則照 game-rules §2–§5 另寫一份，不依賴伺服器的任何計算；SHA-256 用瀏覽器內建的 Web Crypto。
// 共用向量（games/baccarat/shared/testdata/deal_vectors.json）讓這裡和 Go 的 sim 逐位元相同。
import type { BetReturn, Dealt } from '../shared/domain';
import { fmt } from '../shared/format';
import type { Area, Side } from '../shared/rules';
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

/** 一項的結果：相符、部分相符（例如發牌後才進桌、結算還沒到），不符。 */
export type Mark = 'ok' | 'part' | 'ng';

/** 不符時差在哪：「莊的第 2 張」畫面上是什麼、用種子算出是什麼。 */
export interface Diff {
  readonly where: string;
  readonly shown: string;
  readonly recalc: string;
}

/** 牌面對照裡的一張牌；differs 是要框起來的那一張。 */
export interface CompareCard {
  readonly side: Side;
  readonly card: number;
  readonly differs: boolean;
}

/** 牌那一項不符時的上下兩排：畫面上翻開的、用種子重算的。 */
export interface CardCompare {
  readonly shown: readonly CompareCard[];
  readonly recalc: readonly CompareCard[];
  readonly shownResult: string;
  readonly recalcResult: string;
}

export interface VerifyItem {
  readonly key: VerifyKey;
  /** 中性名詞：承諾、牌、勝負、派彩（作廢的局是「本來的牌」）。 */
  readonly title: string;
  readonly ok: boolean;
  readonly mark: Mark;
  /** 面板上一行的短句。 */
  readonly brief: string;
  /** 一句話結論。 */
  readonly summary: string;
  /** 展開後的細節（重算的值與收到的值）。 */
  readonly details: readonly string[];
  /** 不符時差在哪；相符是空的。 */
  readonly diffs: readonly Diff[];
  /** 牌那一項不符時的上下兩排對照；其他是 null。 */
  readonly compare: CardCompare | null;
  /** 整局結論裡講這一項的那一段。 */
  readonly verdictPart: string;
}

export interface VerifyReport {
  readonly roundId: string;
  readonly ok: boolean;
  readonly mark: Mark;
  /** 整局的一句結論，面板最上面那行。 */
  readonly verdict: string;
  /** 不符的項目排在前面。 */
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

/** 一張翻開的牌：哪一邊、哪一張。 */
interface Placed {
  readonly side: Side;
  readonly card: number;
}

/** 依發牌位置排出翻牌順序：閒、莊、閒、莊，再接補牌。 */
function revealOrder(hand: Hand): Placed[] {
  const at = (side: Side, cards: readonly number[], i: number): Placed[] => {
    const card = cards[i];
    return card === undefined ? [] : [{ side, card }];
  };
  return [
    ...at('P', hand.player, 0),
    ...at('B', hand.banker, 0),
    ...at('P', hand.player, 1),
    ...at('B', hand.banker, 1),
    ...at('P', hand.player, 2),
    ...at('B', hand.banker, 2),
  ];
}

const names = (cards: readonly number[]): string => cards.map(cardName).join(' ');

/** 勝負的字：「莊勝 7:5」，勝方的點數寫在前面；和局照閒、莊的順序。 */
export function winText(winner: Area, playerPoint: number, bankerPoint: number): string {
  const p = String(playerPoint);
  const b = String(bankerPoint);
  if (winner === 'T') return `和局 ${p}:${b}`;
  return winner === 'P' ? `閒勝 ${p}:${b}` : `莊勝 ${b}:${p}`;
}

const WIN_NAME: Readonly<Record<Area, string>> = { P: '閒勝', B: '莊勝', T: '和局' };

/** 翻牌順序裡第 i 張是哪一邊的第幾張，例如「莊的第 2 張」。 */
function whereOf(order: readonly Placed[], i: number): string {
  const side = order[i]?.side ?? 'P';
  const nth = order.slice(0, i + 1).filter((c) => c.side === side).length;
  return `${AREA_NAME[side]}的第 ${String(nth)} 張`;
}

/** 自己這局的輸贏：拿回的合計減押的合計。 */
function netText(staked: number, back: number): string {
  const net = back - staked;
  if (net > 0) return `你 +${fmt(net)}`;
  if (net < 0) return `你 −${fmt(-net)}`;
  return '不輸不贏';
}

interface Check {
  readonly ok: boolean;
  readonly mark: Mark;
  readonly title: string;
  readonly brief: string;
  readonly summary: string;
  readonly details: readonly string[];
  readonly diffs?: readonly Diff[];
  readonly compare?: CardCompare | null;
  /** 不符時放進整局結論的一段；沒有就用 summary。 */
  readonly verdict?: string;
}

const item = (key: VerifyKey, c: Check): VerifyItem => ({
  key,
  title: c.title,
  ok: c.ok,
  mark: c.mark,
  brief: c.brief,
  summary: c.summary,
  details: c.details,
  diffs: c.diffs ?? [],
  compare: c.compare ?? null,
  verdictPart: c.verdict ?? c.summary.replace(/。$/, ''),
});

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
  let brief = summary;
  if (ok)
    brief = r.commitEarly ? 'SHA-256(種子) 等於押注前收到的承諾' : '從你進桌到開牌，種子沒有被換過';
  return item('commit', {
    title: '承諾',
    ok,
    mark: ok ? (r.commitEarly ? 'ok' : 'part') : 'ng',
    brief,
    summary,
    details,
  });
}

function checkDeal(cards: readonly number[], hand: Hand, r: RoundRecord): VerifyItem {
  const order = revealOrder(hand);
  const recalcResult = winText(hand.winner, hand.playerPoint, hand.bankerPoint);
  if (r.voided) {
    return item('deal', {
      title: '本來的牌',
      ok: true,
      mark: 'ok',
      brief: `閒 ${names(hand.player)}；莊 ${names(hand.banker)}`,
      summary: `這局作廢沒有開牌；用種子算出本來會發的牌：閒 ${names(hand.player)}，莊 ${names(hand.banker)}。`,
      details: [`發牌位置 0–5：${names(cards)}`],
    });
  }
  if (r.dealt === null) {
    // 不是作廢、種子也公開了，卻沒有牌：發牌訊息沒收到（多半是斷線重連時錯過）。缺資料不能判不符，也不是作廢。
    return item('deal', {
      title: '牌',
      ok: true,
      mark: 'part',
      brief: '沒收到這局的發牌，牌無法比對',
      summary: `沒收到這局的發牌訊息（多半是斷線重連時錯過），畫面上沒有牌可以比對；用種子算出的牌是：閒 ${names(hand.player)}，莊 ${names(hand.banker)}。`,
      details: [
        `重算的翻牌順序：${names(order.map((c) => c.card))}`,
        `發牌位置 0–5：${names(cards)}`,
      ],
    });
  }
  const shown = r.dealt.cards;
  const diffs: Diff[] = [];
  for (let i = 0; i < Math.max(shown.length, order.length); i++) {
    const got = shown[i];
    const want = order[i];
    if (got?.card === want?.card && got?.side === want?.side) continue;
    diffs.push({
      where: want === undefined ? `多翻的第 ${String(i + 1)} 張` : whereOf(order, i),
      shown: got === undefined ? '（沒有）' : cardName(got.card),
      recalc: want === undefined ? '（沒有）' : cardName(want.card),
    });
  }
  const ok = diffs.length === 0;
  const first = diffs[0];
  let summary = `畫面上翻開的 ${String(shown.length)} 張牌，和用種子重算的逐張相同。`;
  let verdict: string | undefined;
  if (shown.length !== order.length) {
    summary = `張數不同：畫面上翻了 ${String(shown.length)} 張，照補牌規則應該是 ${String(order.length)} 張。`;
  } else if (first !== undefined) {
    summary = `${first.where}不同：畫面上是 ${first.shown}，用種子算出是 ${first.recalc}。`;
    verdict = `${first.where}被換過：畫面上是 ${first.shown}，種子算出是 ${first.recalc}`;
  }
  const differs = (a: Placed | undefined, b: Placed | undefined): boolean =>
    a?.card !== b?.card || a?.side !== b?.side;
  const winner = r.winner ?? r.dealt.winner;
  return item('deal', {
    title: '牌',
    ok,
    mark: ok ? 'ok' : 'ng',
    brief: ok
      ? `${String(shown.length)} 張逐張相同`
      : `${diffs.map((d) => d.where).join('、')}不同`,
    summary,
    details: [
      `重算的翻牌順序：${names(order.map((c) => c.card))}`,
      `畫面上的牌：${names(shown.map((c) => c.card))}`,
      `發牌位置 0–5：${names(cards)}`,
    ],
    diffs,
    compare: ok
      ? null
      : {
          shown: shown.map((c, i) => ({
            side: c.side,
            card: c.card,
            differs: differs(c, order[i]),
          })),
          recalc: order.map((c, i) => ({ ...c, differs: differs(c, shown[i]) })),
          shownResult: winText(winner, r.dealt.playerPoints, r.dealt.bankerPoints),
          recalcResult,
        },
    ...(verdict === undefined ? {} : { verdict }),
  });
}

/** 沒收到發牌：沒有點數可比，只比收到的勝方；勝方也沒收到就是缺資料。 */
function checkWinnerOnly(hand: Hand, r: RoundRecord): VerifyItem {
  const want = `閒 ${String(hand.playerPoint)} 點、莊 ${String(hand.bankerPoint)} 點，${WIN_NAME[hand.winner]}`;
  const details = [`閒的牌：${names(hand.player)}`, `莊的牌：${names(hand.banker)}`];
  const got = r.winner;
  if (got === null) {
    return item('outcome', {
      title: '勝負',
      ok: true,
      mark: 'part',
      brief: '沒收到公布的勝負，無法比對',
      summary: `沒收到這局公布的點數與勝負；照補牌規則重算是${want}。`,
      details,
    });
  }
  const ok = got === hand.winner;
  return item('outcome', {
    title: '勝負',
    ok,
    mark: ok ? 'ok' : 'ng',
    brief: ok ? `公布的${WIN_NAME[got]}和重算的相同` : '勝方不同',
    summary: ok
      ? `沒收到點數，只比勝方：照補牌規則重算是${want}，和公布的勝方相同。`
      : `照補牌規則重算是${want}；公布的是${WIN_NAME[got]}。`,
    details,
    diffs: ok ? [] : [{ where: '勝方', shown: WIN_NAME[got], recalc: WIN_NAME[hand.winner] }],
    verdict: `勝負從${WIN_NAME[hand.winner]}變成${WIN_NAME[got]}`,
  });
}

function checkOutcome(hand: Hand, r: RoundRecord): VerifyItem {
  const dealt = r.dealt;
  if (dealt === null) return checkWinnerOnly(hand, r);
  const diffs: Diff[] = [];
  if (dealt.playerPoints !== hand.playerPoint) {
    diffs.push({
      where: '閒的點數',
      shown: String(dealt.playerPoints),
      recalc: String(hand.playerPoint),
    });
  }
  if (dealt.bankerPoints !== hand.bankerPoint) {
    diffs.push({
      where: '莊的點數',
      shown: String(dealt.bankerPoints),
      recalc: String(hand.bankerPoint),
    });
  }
  // 公布的勝方：勝方的廣播與發牌訊息裡的勝方都要對（兩者不一致時列出不對的那個）。
  const announced = r.winner !== hand.winner ? r.winner : dealt.winner;
  if (announced !== hand.winner) {
    diffs.push({
      where: '勝方',
      shown: announced === null ? '?' : WIN_NAME[announced],
      recalc: WIN_NAME[hand.winner],
    });
  }
  const ok = diffs.length === 0;
  const want = `閒 ${String(hand.playerPoint)} 點、莊 ${String(hand.bankerPoint)} 點，${AREA_NAME[hand.winner]}${hand.winner === 'T' ? '局' : '勝'}`;
  const got = `閒 ${String(dealt.playerPoints)} 點、莊 ${String(dealt.bankerPoints)} 點，${r.winner === null ? '?' : AREA_NAME[r.winner] + (r.winner === 'T' ? '局' : '勝')}`;
  const recalc = winText(hand.winner, hand.playerPoint, hand.bankerPoint);
  const winDiff = diffs.find((d) => d.where === '勝方');
  return item('outcome', {
    title: '勝負',
    ok,
    mark: ok ? 'ok' : 'ng',
    brief: ok ? `${recalc}，和公布的相同` : `${diffs.map((d) => d.where).join('、')}不同`,
    summary: ok
      ? `照補牌規則重算：${want}，和公布的相同。`
      : `照補牌規則重算是${want}；公布的是${got}。`,
    details: [`閒的牌：${names(hand.player)}`, `莊的牌：${names(hand.banker)}`],
    diffs,
    verdict:
      winDiff === undefined
        ? '公布的點數和重算的不同'
        : `勝負從${winDiff.recalc}變成${winDiff.shown}`,
  });
}

function checkSettle(hand: Hand, r: RoundRecord): VerifyItem {
  const title = '派彩';
  if (r.bets.length === 0 && (r.returns ?? []).length === 0) {
    return item('settle', {
      title,
      ok: true,
      mark: 'ok',
      brief: '這局沒有押注',
      summary: '這局你沒有押注，沒有結算要對。',
      details: [],
    });
  }
  if (r.returns === null) {
    // 種子公開了、自己的結算還沒到（或斷線錯過了）：不能說對也不能說錯，先不比對。
    return item('settle', {
      title,
      ok: true,
      mark: 'part',
      brief: '還沒收到你這局的結算，派彩先不比對',
      summary: `你押了 ${String(r.bets.length)} 注，但還沒收到這局的結算：派彩這一項等收到再驗。`,
      details: r.bets.map((b) => `押${AREA_NAME[b.area]} ${fmt(b.amount)}`),
    });
  }
  const returns = r.returns;
  const mine = new Set(r.bets.map((b) => b.id));
  const problems: string[] = [];
  const parts: string[] = [];
  const diffs: Diff[] = [];
  const details: string[] = [];
  const label = (area: Area, amount: number): string => `押${AREA_NAME[area]} ${fmt(amount)}`;
  // 先看注對不對得上：自己押的每一注都要在結算裡、金額與區相同；結算裡不能多出沒押的注。
  // 斷線期間的局本機沒有注的紀錄（bets 是空的），只核對伺服器列出的。
  for (const b of r.bets) {
    const got = returns.find((x) => x.betId === b.id);
    if (got === undefined) {
      problems.push(`${label(b.area, b.amount)} 沒有出現在結算裡。`);
      diffs.push({ where: label(b.area, b.amount), shown: '結算裡沒有', recalc: '你押了這一注' });
    } else if (got.area !== b.area || got.amount !== b.amount) {
      problems.push(`${label(b.area, b.amount)} 在結算裡變成${label(got.area, got.amount)}。`);
      diffs.push({
        where: label(b.area, b.amount),
        shown: `${AREA_NAME[got.area]} ${fmt(got.amount)}`,
        recalc: `${AREA_NAME[b.area]} ${fmt(b.amount)}`,
      });
    }
  }
  for (const b of returns) {
    if (r.bets.length > 0 && !mine.has(b.betId)) {
      problems.push(`${label(b.area, b.amount)} 在結算裡，但你沒有押這一注。`);
      diffs.push({ where: label(b.area, b.amount), shown: '在結算裡', recalc: '你沒有押' });
    }
  }
  parts.push(...problems.map((p) => p.replace(/。$/, '')));
  for (const b of returns) {
    if (r.bets.length > 0 && !mine.has(b.betId)) continue;
    const want = returnOf(b.area, b.amount, hand.winner);
    details.push(`${label(b.area, b.amount)}：拿回 ${fmt(b.returned)}，重算 ${fmt(want)}`);
    if (want === b.returned) continue;
    const where = `${label(b.area, b.amount)} 拿回`;
    diffs.push({ where, shown: fmt(b.returned), recalc: fmt(want) });
    problems.push(
      b.returned < want
        ? `${label(b.area, b.amount)}：只拿回 ${fmt(b.returned)}，照賠率該拿回 ${fmt(want)}。`
        : `${label(b.area, b.amount)}：拿回 ${fmt(b.returned)}，照賠率應該是 ${fmt(want)}。`,
    );
    parts.push(
      `${label(b.area, b.amount)} ${b.returned < want ? '少拿' : '多拿'} ${fmt(Math.abs(want - b.returned))}`,
    );
  }
  if (r.bets.length === 0)
    details.push('這局你不在線上時結算，本機沒有注的紀錄：只核對伺服器列出的注。');
  const staked = returns.reduce((n, b) => n + b.amount, 0);
  const back = returns.reduce((n, b) => n + b.returned, 0);
  const ok = problems.length === 0;
  const net = netText(staked, back);
  return item('settle', {
    title,
    ok,
    mark: ok ? 'ok' : 'ng',
    brief: ok
      ? `${String(returns.length)} 注照賠率都對，${net}`
      : `${diffs.map((d) => d.where).join('、')}不同`,
    summary: ok
      ? `你的 ${String(returns.length)} 注照賠率重算都相同：押 ${fmt(staked)}，拿回 ${fmt(back)}（${net}）。`
      : problems.length === 1
        ? (problems[0] ?? '')
        : `有 ${String(problems.length)} 處不同：${problems[0] ?? ''}`,
    details,
    diffs,
    verdict: parts.join('，'),
  });
}

/** 作廢的局：每一注都要全數退回（game-rules §6，作廢退回是純退款 `a`）。 */
function checkRefund(r: RoundRecord): VerifyItem {
  const title = '退回';
  const label = (area: Area, amount: number): string => `押${AREA_NAME[area]} ${fmt(amount)}`;
  if (r.returns === null) {
    return item('settle', {
      title,
      ok: true,
      mark: 'part',
      brief: '還沒收到你這局的退回，先不比對',
      summary: `你押了 ${String(r.bets.length)} 注，但還沒收到這局的退回：這一項等收到再驗。`,
      details: r.bets.map((b) => label(b.area, b.amount)),
    });
  }
  const returns = r.returns;
  const diffs: Diff[] = [];
  const problems: string[] = [];
  const parts: string[] = [];
  for (const b of r.bets) {
    if (returns.some((x) => x.betId === b.id)) continue;
    const l = label(b.area, b.amount);
    diffs.push({ where: l, shown: '沒有退回', recalc: '全數退回' });
    problems.push(`${l} 沒有退回。`);
    parts.push(`${l} 沒有退回`);
  }
  for (const b of returns) {
    if (b.returned === b.amount) continue;
    const l = label(b.area, b.amount);
    diffs.push({ where: `${l} 退回`, shown: fmt(b.returned), recalc: fmt(b.amount) });
    problems.push(
      b.returned < b.amount
        ? `${l}：只退回 ${fmt(b.returned)}，作廢應該全數退回 ${fmt(b.amount)}。`
        : `${l}：退回 ${fmt(b.returned)}，作廢只該退回押注的 ${fmt(b.amount)}。`,
    );
    parts.push(
      `${l} ${b.returned < b.amount ? '少退' : '多退'} ${fmt(Math.abs(b.amount - b.returned))}`,
    );
  }
  const ok = problems.length === 0;
  const back = returns.reduce((n, b) => n + b.returned, 0);
  return item('settle', {
    title,
    ok,
    mark: ok ? 'ok' : 'ng',
    brief: ok
      ? `${String(returns.length)} 注都全數退回`
      : `${diffs.map((d) => d.where).join('、')}不同`,
    summary: ok
      ? `這局作廢，你的 ${String(returns.length)} 注都全數退回（合計 ${fmt(back)}）。`
      : problems.length === 1
        ? (problems[0] ?? '')
        : `有 ${String(problems.length)} 處不同：${problems[0] ?? ''}`,
    details: returns.map(
      (b) => `${label(b.area, b.amount)}：退回 ${fmt(b.returned)}，應退 ${fmt(b.amount)}`,
    ),
    diffs,
    verdict: parts.join('，'),
  });
}

function voidVerdict(r: RoundRecord, late: boolean, refund: VerifyItem | undefined): string {
  if (refund !== undefined && !refund.ok) return `這局作廢，${refund.verdictPart}。`;
  const base = `${late ? '從你進桌到開牌，種子沒有被換過' : '種子和承諾相符'}；這局作廢沒有開牌，用種子算出本來會發的牌`;
  if (refund === undefined) return `${base}。`;
  if (refund.mark === 'part') return `${base}；你這局的退回還沒收到。`;
  return `${base}；你押的 ${String((r.returns ?? []).length)} 注都全數退回。`;
}

/** 幾段用「；」接成一句，空的段略過。 */
const sentence = (...parts: readonly string[]): string =>
  `${parts.filter((p) => p !== '').join('；')}。`;

/**
 * 整局的一句結論。不符時先說差在哪，再說後果：勝負與派彩有沒有變（設計稿的標題，例如
 * 「莊的第 2 張被換過：…，勝負從閒勝變成莊勝；押閒 500 少拿 1,000。」）；相符的說驗到了什麼、哪一段驗不到。
 */
function verdictOf(r: RoundRecord, items: readonly VerifyItem[], hand: Hand | null): string {
  const by = (k: VerifyKey): VerifyItem | undefined => items.find((i) => i.key === k);
  const commit = by('commit');
  if (commit !== undefined && !commit.ok) return commit.summary;
  // 種子算不出牌時承諾那一項一定不符，上一行就回了；這行只是讓型別收斂。
  if (hand === null) return commit?.summary ?? '';
  const late = commit?.mark === 'part';
  const deal = by('deal');
  const outcome = by('outcome');
  const settle = by('settle');
  if (r.voided) return voidVerdict(r, late, settle);
  const win = WIN_NAME[hand.winner];
  const mine = r.bets.length > 0 || (r.returns ?? []).length > 0;
  const paid = mine && settle?.mark === 'ok';
  /** 派彩那一段：不對說差多少、沒到說沒到、沒押說沒押；對的時候說什麼由呼叫端給。 */
  const settleText = (whenPaid: string): string => {
    if (settle !== undefined && !settle.ok) return settle.verdictPart;
    if (settle?.mark === 'part') return '你這局的結算還沒收到';
    return mine ? whenPaid : '這局你沒押';
  };
  if (items.some((i) => !i.ok)) {
    if (outcome !== undefined && !outcome.ok) {
      let lead = '牌都對得上，但';
      if (deal?.mark === 'ng') lead = `${deal.verdictPart}，`;
      else if (deal?.mark === 'part') lead = '沒收到這局的發牌，';
      return sentence(
        `${lead}${outcome.verdictPart}`,
        settleText('你的派彩照重算的勝負給，沒有算錯'),
      );
    }
    if (deal?.mark === 'ng') {
      const same = paid ? '勝負和你的派彩都沒有變' : '勝負沒有變';
      return sentence(deal.verdictPart, `${same}，還是${win}`, settleText(''));
    }
    // 牌與勝負都對（或沒收到牌、勝負對）：只剩派彩不對。
    const lead =
      deal?.mark === 'part'
        ? '沒收到這局的發牌，牌無法比對；公布的勝負和重算的相同，但'
        : '牌和勝負都對得上，但';
    return `${lead}${settle?.verdictPart ?? ''}。`;
  }
  if (deal?.mark === 'part') {
    return sentence(
      '沒收到這局的發牌（多半是斷線重連時錯過），牌無法比對',
      outcome?.mark === 'ok' ? `公布的勝負和重算的相同，還是${win}` : '公布的勝負也沒收到',
      settleText('你的派彩照賠率都對'),
    );
  }
  const noResult = settle?.mark === 'part';
  if (late) {
    const rest = noResult ? '牌和勝負都對得上（你這局的結算還沒收到）' : '牌、勝負和派彩都對得上';
    return `從你進桌到開牌，種子沒有被換過，${rest}；但你是發牌後才進桌的，押注前有沒有換過，這局驗不到。`;
  }
  if (noResult) return '種子、牌和勝負都對得上；你這局的結算還沒收到，派彩等收到再驗。';
  if (r.bets.length === 0 && (r.returns ?? []).length === 0)
    return '牌和勝負都和用公開種子重算的相同；這局你沒有押注。';
  return '牌、勝負和你的派彩，都和用公開種子重算的相同。';
}

function markOf(items: readonly VerifyItem[]): Mark {
  if (items.some((i) => i.mark === 'ng')) return 'ng';
  return items.some((i) => i.mark === 'part') ? 'part' : 'ok';
}

/** 驗算一局；種子還沒公開時不該呼叫（畫面只讓有種子的局按）。不符的項目排在前面。 */
export async function verifyRound(r: RoundRecord): Promise<VerifyReport> {
  const seed = fromHex(r.seed ?? '');
  const seedOk = seed.length === 32;
  const gotCommit = seedOk ? toHex(await commitOf(seed)) : '';
  const commit = checkCommit(seedOk, gotCommit, r);
  let items: VerifyItem[] = [commit];
  let hand: Hand | null = null;
  if (seedOk) {
    const cards = await deal(seed);
    const h = play(cards);
    hand = h;
    // 作廢的局有押注（或收到退回）才多一項「退回」。
    const refund = r.bets.length > 0 || (r.returns ?? []).length > 0 ? [checkRefund(r)] : [];
    items = r.voided
      ? [commit, checkDeal(cards, h, r), ...refund]
      : [commit, checkDeal(cards, h, r), checkOutcome(h, r), checkSettle(h, r)];
  }
  const sorted = [...items.filter((i) => !i.ok), ...items.filter((i) => i.ok)];
  return {
    roundId: r.roundId,
    ok: items.every((i) => i.ok),
    mark: markOf(items),
    verdict: verdictOf(r, items, hand),
    items: sorted,
  };
}
