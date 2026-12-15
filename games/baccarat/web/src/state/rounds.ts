// 每局保存驗算要用的紀錄（game-rules §5.4）：只從伺服器的訊息取，一則訊息只改它那一局的紀錄。
// 純函式；reducer 每收到一則訊息就交給 trackRound，驗算（verify.ts）只讀這份紀錄。
import type { ServerMsg } from '../shared/domain';
import type { RoundRecord } from './verify';

/** 最多留幾局；和路單同樣長，最舊的先丟。 */
export const ROUNDS_KEPT = 60;

function blank(roundId: string, commit: string, commitEarly: boolean): RoundRecord {
  return {
    roundId,
    commit,
    commitEarly,
    dealt: null,
    winner: null,
    seed: null,
    voided: false,
    bets: [],
    returns: null,
  };
}

function append(rounds: readonly RoundRecord[], r: RoundRecord): readonly RoundRecord[] {
  if (rounds.some((x) => x.roundId === r.roundId)) return rounds;
  return [...rounds, r].slice(-ROUNDS_KEPT);
}

/** 改 roundId 那一局的紀錄；沒有那一局（還沒收到承諾）就不動。 */
function update(
  rounds: readonly RoundRecord[],
  roundId: string,
  f: (r: RoundRecord) => RoundRecord,
): readonly RoundRecord[] {
  return rounds.map((r) => (r.roundId === roundId ? f(r) : r));
}

type Bet = RoundRecord['bets'][number];

function withBet(r: RoundRecord, b: Bet): RoundRecord {
  return r.bets.some((x) => x.id === b.id) ? r : { ...r, bets: [...r.bets, b] };
}

/** 重連時同一局的快照：補上新的、不蓋掉已有的；承諾與「是否押注前」照第一次。 */
function merge(old: RoundRecord, r: RoundRecord): RoundRecord {
  let out = old;
  for (const b of r.bets) out = withBet(out, b);
  return {
    ...out,
    dealt: r.dealt ?? old.dealt,
    winner: r.winner ?? old.winner,
    seed: r.seed ?? old.seed,
    voided: old.voided || r.voided,
    returns: r.returns ?? old.returns,
  };
}

export function trackRound(rounds: readonly RoundRecord[], m: ServerMsg): readonly RoundRecord[] {
  switch (m.type) {
    case 'snapshot': {
      // 停桌的快照沒有承諾。只有開放下注中拿到的承諾算「押注前」。
      if (m.seedCommit === '') return rounds;
      let r = blank(m.roundId, m.seedCommit, m.phase === 'open');
      for (const b of m.myBets) {
        if (b.state === 'accepted') r = withBet(r, { id: b.id, area: b.area, amount: b.amount });
      }
      if (m.dealt?.roundId === m.roundId) r = { ...r, dealt: m.dealt };
      const last = m.lastResult;
      if (last?.roundId === m.roundId) {
        r = { ...r, seed: last.seed, voided: last.voided, returns: last.returns };
        if (!last.voided && r.dealt !== null) r = { ...r, winner: r.dealt.winner };
      }
      // 重連：已經有這一局的紀錄就補上快照帶來的，承諾照第一次收到時。
      const known = rounds.some((x) => x.roundId === m.roundId);
      let next = known ? update(rounds, m.roundId, (old) => merge(old, r)) : append(rounds, r);
      // 離線時結算的上一局：快照附的結果補進那一局（protocol §6、table §9）。
      if (last !== null && last.roundId !== m.roundId) {
        // 勝方的廣播在離線時錯過了：用同一局發牌訊息裡伺服器公布的勝方。
        next = update(next, last.roundId, (old) => ({
          ...old,
          seed: last.seed,
          voided: old.voided || last.voided,
          returns: last.returns,
          winner: old.winner ?? (last.voided ? null : (old.dealt?.winner ?? null)),
        }));
      }
      return next;
    }
    case 'opened':
      return append(rounds, blank(m.roundId, m.seedCommit, true));
    case 'accepted':
      return update(rounds, m.roundId, (r) =>
        withBet(r, { id: m.bet.id, area: m.bet.area, amount: m.bet.amount }),
      );
    case 'dealt':
      return update(rounds, m.dealt.roundId, (r) => ({ ...r, dealt: m.dealt }));
    case 'result':
      return update(rounds, m.roundId, (r) => ({ ...r, winner: m.winner, seed: m.seed }));
    case 'my-result':
      return update(rounds, m.result.roundId, (r) => ({
        ...r,
        seed: m.result.seed,
        voided: r.voided || m.result.voided,
        returns: m.result.returns,
      }));
    case 'voided':
      return update(rounds, m.roundId, (r) => ({ ...r, voided: true, seed: m.seed }));
    case 'rejected':
    case 'totals':
    case 'closed':
    case 'paused':
    case 'pong':
    case 'error':
      return rounds;
  }
}
