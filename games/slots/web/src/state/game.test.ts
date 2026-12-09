import { describe, expect, test } from 'vitest';
import type { ActiveSeed, Round, ServerMsg } from '../shared/domain';
import { INITIAL, blocked, shownBalance, step } from './game';
import type { Effect, Event, State } from './game';

const V = 'h/1';
const PENDING = { commit: 'p1', version: V };
const ACTIVE: ActiveSeed = { commit: 'p1', clientSeed: 'seed-1', version: V };

let n = 0;
const fresh = { roundId: () => `r${++n}`, clientSeed: () => 'seed-1' };

function welcome(over: Partial<ServerMsg & { type: 'welcome' }> = {}): Event {
  return {
    type: 'welcome',
    balance: 5000,
    lineBets: [1, 2, 5, 10],
    betUnits: 10,
    rtp: '24/25',
    version: V,
    active: ACTIVE,
    pending: { commit: 'p2', version: V },
    unacked: null,
    ...over,
  };
}

function round(id: string, over: Partial<Round> = {}): Round {
  return {
    roundId: id,
    lineBet: 1,
    totalBet: 10,
    commit: 'p1',
    stops: [0, 0, 0, 0, 0],
    window: Array<string>(15).fill('CHERRY'),
    wins: [],
    totalWin: 0,
    balanceBefore: 5000,
    balanceAfter: 4990,
    ...over,
  };
}

/** 依序送事件，回傳最後的狀態與全部的副作用。 */
function run(s: State, ...events: Event[]): { s: State; fx: Effect[] } {
  const fx: Effect[] = [];
  for (const e of events) {
    const next = step(s, e, fresh);
    s = next.state;
    fx.push(...next.effects);
  }
  return { s, fx };
}

const sent = (fx: Effect[]) => fx.flatMap((f) => (f.type === 'send' ? [f.msg] : []));
const ready = () => run(INITIAL, welcome()).s;

describe('進場', () => {
  test('第一次進來：看到承諾之後才產生玩家種子並啟用，啟用前不能轉', () => {
    const { s, fx } = run(INITIAL, welcome({ active: null, pending: PENDING }));
    expect(s.phase).toBe('seeding');
    expect(blocked(s)).toBe('loading');
    expect(sent(fx)).toEqual([{ type: 'activate', clientSeed: 'seed-1', commit: 'p1' }]);
    const done = run(s, { type: 'seedActivated', active: ACTIVE }).s;
    expect(done.phase).toBe('idle');
    expect(done.seed).toEqual(ACTIVE);
    expect(blocked(done)).toBeNull();
  });

  test('伺服器啟用的不是我們送的種子：停下來，不自動換', () => {
    const { s } = run(
      INITIAL,
      welcome({ active: null, pending: PENDING }),
      { type: 'seedActivated', active: { ...ACTIVE, clientSeed: 'other' } },
      { type: 'spin' },
    );
    expect(s.phase).toBe('halted');
    expect(s.halt).toBe('seed');
  });

  test('重連後種子期變了或不見了（伺服器重啟）：停下來', () => {
    expect(
      run(ready(), { type: 'down' }, welcome({ active: { ...ACTIVE, commit: 'x' } })).s.halt,
    ).toBe('seed');
    expect(run(ready(), { type: 'down' }, welcome({ active: null, pending: PENDING })).s.halt).toBe(
      'reset',
    );
  });

  test('種子期的版本和生效版本不同：停下來（第一版不做版本切換）', () => {
    expect(run(INITIAL, welcome({ version: 'h2/1' })).s.halt).toBe('outdated');
  });

  test('有未確認的局：直接呈現它，停輪後確認', () => {
    const r = round('old', { lineBet: 5, totalBet: 50, balanceAfter: 5100, totalWin: 150 });
    const { s } = run(INITIAL, welcome({ unacked: r }));
    expect(s.phase).toBe('landing');
    expect(s.lineBet).toBe(5);
    const { s: after, fx } = run(s, { type: 'landed' });
    expect(after.balance).toBe(5100);
    expect(sent(fx)).toEqual([{ type: 'ack', roundId: 'old' }]);
  });
});

describe('一局', () => {
  test('按下送出一個局號；結果到了停輪；停輪後才加贏分並確認', () => {
    let { s, fx } = run(ready(), { type: 'bet', lineBet: 5 }, { type: 'spin' });
    const spin = sent(fx)[0];
    expect(spin).toMatchObject({ type: 'spin', lineBet: 5, commit: 'p1' });
    expect(s.phase).toBe('waiting');
    expect(shownBalance(s)).toBe(4950);
    expect(run(s, { type: 'spin' }).fx).toEqual([]); // 轉動中再按沒有作用

    const id = spin?.type === 'spin' ? spin.roundId : '';
    const r = round(id, { lineBet: 5, totalBet: 50, totalWin: 200, balanceAfter: 5150 });
    ({ s } = run(s, { type: 'spinResult', round: r }));
    expect(s.phase).toBe('landing');
    expect(shownBalance(s)).toBe(4950);
    ({ s, fx } = run(s, { type: 'landed' }));
    expect(s.phase).toBe('idle');
    expect(shownBalance(s)).toBe(5150);
    expect(sent(fx)).toEqual([{ type: 'ack', roundId: id }]);
  });

  // 單局驗算只看得到伺服器回的局；線注、承諾被一致地改寫時驗算照樣對得上，所以要和送出的請求比。
  test.each([
    ['線注被改寫（總押注跟著改）', { lineBet: 2, totalBet: 20 }],
    ['承諾不是這個種子期的', { commit: 'other' }],
    ['總押注不是線注乘以單位數', { totalBet: 49 }],
  ])('結果和請求對不上：%s，停在種子警示', (_, over: Partial<Round>) => {
    let { s, fx } = run(ready(), { type: 'bet', lineBet: 5 }, { type: 'spin' });
    const spin = sent(fx)[0];
    const id = spin?.type === 'spin' ? spin.roundId : '';
    ({ s, fx } = run(s, {
      type: 'spinResult',
      round: round(id, { lineBet: 5, totalBet: 50, ...over }),
    }));
    expect(s.phase).toBe('halted');
    expect(s.halt).toBe('seed');
    expect(sent(fx)).toEqual([]); // 不確認這一局
  });

  test('不是這一局的結果不理', () => {
    const s = run(ready(), { type: 'spin' }).s;
    expect(run(s, { type: 'spinResult', round: round('other') }).s).toBe(s);
  });

  test('沒有回應：3 秒後重送同一局號，之後每 5 秒，3 次後重建連線', () => {
    let { s, fx } = run(ready(), { type: 'spin' });
    const first = sent(fx)[0];
    expect(fx).toContainEqual({ type: 'timeoutIn', ms: 3000 });
    for (let i = 0; i < 3; i++) {
      ({ s, fx } = run(s, { type: 'timeout' }));
      expect(sent(fx)).toEqual([first]);
      expect(fx).toContainEqual({ type: 'timeoutIn', ms: 5000 });
    }
    ({ fx } = run(s, { type: 'timeout' }));
    expect(fx).toEqual([{ type: 'reconnect' }]);
  });

  test('斷線重連：伺服器沒有這一局就以同一局號重送；有就呈現', () => {
    const { s, fx } = run(ready(), { type: 'spin' }, { type: 'down' });
    const first = sent(fx)[0];
    expect(s.online).toBe(false);
    const again = run(s, welcome());
    expect(again.s.phase).toBe('waiting');
    expect(sent(again.fx)).toEqual([first]);
    const id = first?.type === 'spin' ? first.roundId : '';
    expect(run(s, welcome({ unacked: round(id) })).s.phase).toBe('landing');
  });

  // 轉到一半斷線再重連是最常見的恢復路徑：帶回的就是手上這一局時，一樣要和送出的請求比。
  test.each([
    ['重連的 Welcome', (_id: string, r: Round): Event => welcome({ unacked: r })],
    [
      '有沒看過的局的拒絕',
      (id: string, r: Round): Event => ({
        type: 'rejected',
        roundId: id,
        code: 'unseen',
        retryAfterMs: 0,
        balance: 5000,
        unseen: r,
      }),
    ],
  ])('%s帶回手上這一局，但線注被改寫：停在種子警示', (_, msg) => {
    const { s, fx } = run(ready(), { type: 'bet', lineBet: 5 }, { type: 'spin' }, { type: 'down' });
    const first = sent(fx)[0];
    const id = first?.type === 'spin' ? first.roundId : '';
    expect(run(s, msg(id, round(id, { lineBet: 5, totalBet: 50 }))).s.phase).toBe('landing'); // 對照組
    const bad = run(s, msg(id, round(id, { lineBet: 1, totalBet: 10 })));
    expect(bad.s).toMatchObject({ phase: 'halted', halt: 'seed' });
    expect(sent(bad.fx)).toEqual([]); // 不確認這一局
  });

  test('拒絕：積分不足、維護中、格式錯都回待機，積分以伺服器為準', () => {
    const s = run(ready(), { type: 'spin' }).s;
    const id = s.request?.type === 'spin' ? s.request.roundId : '';
    const reject = (code: (ServerMsg & { type: 'rejected' })['code'], balance = 3) =>
      run(s, { type: 'rejected', roundId: id, code, retryAfterMs: 0, balance, unseen: null }).s;
    expect(reject('insufficient')).toMatchObject({
      phase: 'idle',
      notice: 'insufficient',
      balance: 3,
    });
    expect(reject('unavailable-title')).toMatchObject({ phase: 'idle', notice: 'unavailable' });
    expect(reject('invalid', 0)).toMatchObject({ phase: 'idle', notice: 'failed', balance: 5000 });
    expect(reject('seed')).toMatchObject({ phase: 'halted', halt: 'seed' });
    const busy = run(s, {
      type: 'rejected',
      roundId: id,
      code: 'busy',
      retryAfterMs: 2500,
      balance: 0,
      unseen: null,
    });
    expect(busy.s.phase).toBe('waiting');
    expect(busy.fx).toEqual([{ type: 'timeoutIn', ms: 2500 }]);
  });

  test('還有沒看過的局：先呈現那一局，這次按下不算', () => {
    const s = run(ready(), { type: 'spin' }).s;
    const id = s.request?.type === 'spin' ? s.request.roundId : '';
    const old = round('old');
    const next = run(s, {
      type: 'rejected',
      roundId: id,
      code: 'unseen',
      retryAfterMs: 0,
      balance: 4990,
      unseen: old,
    }).s;
    expect(next.phase).toBe('landing');
    expect(next.round).toBe(old);
    expect(next.request).toBeNull();
  });

  test('餘額不夠總押注不能轉；調低線注就可以', () => {
    const s = run(INITIAL, welcome({ balance: 30 }), { type: 'bet', lineBet: 5 }).s;
    expect(blocked(s)).toBe('insufficient');
    expect(run(s, { type: 'spin' }).fx).toEqual([]);
    expect(blocked(run(s, { type: 'bet', lineBet: 2 }).s)).toBeNull();
  });

  test('停下來之後什麼事件都不理', () => {
    const s = run(ready(), { type: 'halt', reason: 'replaced' }).s;
    expect(run(s, welcome(), { type: 'spin' }).s).toBe(s);
  });
});
