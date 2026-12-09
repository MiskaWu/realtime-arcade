import { describe, expect, test } from 'vitest';
import type { ActiveSeed, FreeSpin, Round, SeedRecord, ServerMsg } from '../shared/domain';
import { INITIAL, blocked, canSkip, progress, shownBalance, step } from './game';
import type { Effect, Event, State } from './game';

const V = 'h/1';
const PENDING = { commit: 'p1', version: V };
const ACTIVE: ActiveSeed = { commit: 'p1', clientSeed: 'seed-1', version: V, nextNonce: 0 };

let n = 0;
const fresh = { roundId: () => `r${++n}`, clientSeed: () => 'seed-1' };
/** 每次產生的玩家種子都和第一次不同：用來確認重送的是紀錄裡的那一個。 */
const otherSeeds = { roundId: () => `r${++n}`, clientSeed: () => 'seed-new' };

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
    clientSeed: 'seed-1',
    nonce: 0,
    stops: [0, 0, 0, 0, 0],
    window: Array<string>(15).fill('CHERRY'),
    wins: [],
    totalWin: 0,
    balanceBefore: 5000,
    balanceAfter: 4990,
    freeSpins: [],
    ...over,
  };
}

/** 依序送事件，回傳最後的狀態與全部的副作用。 */
function runWith(f: typeof fresh, s: State, ...events: Event[]): { s: State; fx: Effect[] } {
  const fx: Effect[] = [];
  for (const e of events) {
    const next = step(s, e, f);
    s = next.state;
    fx.push(...next.effects);
  }
  return { s, fx };
}
const run = (s: State, ...events: Event[]) => runWith(fresh, s, ...events);

/** 重新整理：記憶體裡的都沒了，只剩 localStorage 的換種子紀錄與上次暫停的局。 */
const reload = (s: State): State => ({ ...INITIAL, record: s.record, flagged: s.flagged });
const spinId = (fx: Effect[]): string => {
  const m = sent(fx).find((x) => x.type === 'spin');
  return m?.type === 'spin' ? m.roundId : '';
};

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
      run(ready(), { type: 'down' }, welcome({ active: { ...ACTIVE, commit: 'x' } })).s.warning,
    ).toEqual({ reason: 'epoch', server: { ...ACTIVE, commit: 'x' } });
    // 同一期，序號卻比先前小：已結算的局被抹掉了。
    expect(
      run(
        run(ready(), { type: 'down' }, welcome({ active: { ...ACTIVE, nextNonce: 3 } })).s,
        { type: 'down' },
        welcome({ active: { ...ACTIVE, nextNonce: 2 } }),
      ).s.warning,
    ).toEqual({ reason: 'epoch', server: { ...ACTIVE, nextNonce: 2 } });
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
    // 局號已經用過：這次沒有扣注，但不能說那一局沒有成立。
    expect(reject('conflict', 0)).toMatchObject({
      phase: 'idle',
      notice: 'conflict',
      balance: 5000,
    });
    expect(reject('seed')).toMatchObject({
      phase: 'halted',
      halt: 'seed',
      warning: { reason: 'rejected' },
    });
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

const REC: SeedRecord = {
  commit: 'p1',
  clientSeed: 'seed-1',
  version: V,
  before: null,
  done: false,
};
/** 第一次進入、送出 ActivateSeed 之後斷線。 */
const midway = () => run(INITIAL, welcome({ active: null, pending: PENDING }), { type: 'down' }).s;
const sameTab = (s: State) => s;

describe('換種子紀錄與重連（game-rules §2.1、§2.2 第 1 步、§2.3 第 3 點）', () => {
  test('送出 ActivateSeed 的同一步寫好換種子紀錄', () => {
    const { s, fx } = run(INITIAL, welcome({ active: null, pending: PENDING }));
    expect(s.record).toEqual(REC);
    expect(sent(fx)).toEqual([{ type: 'activate', clientSeed: 'seed-1', commit: 'p1' }]);
  });

  test('啟用完成，紀錄記為已結束', () => {
    const s = run(INITIAL, welcome({ active: null, pending: PENDING }), {
      type: 'seedActivated',
      active: ACTIVE,
    }).s;
    expect(s.record).toEqual({ ...REC, done: true });
    expect(s.foreign).toBe(false);
  });

  test.each([
    ['玩家種子', { ...ACTIVE, clientSeed: 'other' }],
    ['版本組合', { ...ACTIVE, version: 'h9/1' }],
  ])('SeedActivated 帶回的%s和送出的不同：停在種子警示', (_, active) => {
    const s = run(INITIAL, welcome({ active: null, pending: PENDING }), {
      type: 'seedActivated',
      active,
    }).s;
    expect(s).toMatchObject({ phase: 'halted', halt: 'seed' });
    expect(s.warning).toEqual({ reason: 'clientSeed', server: active });
  });

  // 換種子中斷線，同一頁重連或重新整理後只剩紀錄：兩種都照紀錄處理。
  test.each([
    ['同一頁重連', sameTab],
    ['重新整理', reload],
  ])('%s，還沒生效：重送同一個玩家種子，不換新的', (_, after) => {
    const { s, fx } = runWith(
      otherSeeds,
      after(midway()),
      welcome({ active: null, pending: PENDING }),
    );
    expect(s.phase).toBe('seeding');
    expect(sent(fx)).toEqual([{ type: 'activate', clientSeed: 'seed-1', commit: 'p1' }]);
    expect(s.record).toEqual(REC);
  });

  test.each([
    ['同一頁重連', sameTab],
    ['重新整理', reload],
  ])('%s，已經生效且和紀錄相符：接受，可以轉', (_, after) => {
    const { s, fx } = run(after(midway()), welcome());
    expect(s).toMatchObject({ phase: 'idle', seed: ACTIVE, foreign: false });
    expect(s.record?.done).toBe(true);
    expect(sent(fx)).toEqual([]);
  });

  test.each([
    ['同一頁重連', '玩家種子', sameTab, { active: { ...ACTIVE, clientSeed: 'other' } }],
    ['重新整理', '玩家種子', reload, { active: { ...ACTIVE, clientSeed: 'other' } }],
    [
      '同一頁重連',
      '版本組合',
      sameTab,
      { active: { ...ACTIVE, version: 'h9/1' }, version: 'h9/1' },
    ],
    ['重新整理', '版本組合', reload, { active: { ...ACTIVE, version: 'h9/1' }, version: 'h9/1' }],
  ])(
    '%s，Welcome 帶回的種子期%s和送出的不同：停在種子警示，不能轉',
    (_, _what, after, over: Partial<ServerMsg & { type: 'welcome' }>) => {
      const { s, fx } = run(after(midway()), welcome(over), { type: 'spin' });
      expect(s).toMatchObject({ phase: 'halted', halt: 'seed' });
      expect(s.warning).toEqual({ reason: 'clientSeed', server: over.active });
      expect(sent(fx)).toEqual([]);
    },
  );

  test('啟用的是另一期（別的裝置或沒有紀錄）：標示「不是在這個瀏覽器啟用的」，不擋', () => {
    const elsewhere = { ...ACTIVE, commit: 'p0', clientSeed: 'elsewhere' };
    const { s } = run(reload(midway()), welcome({ active: elsewhere }));
    expect(s).toMatchObject({ phase: 'idle', foreign: true, seed: elsewhere });
    expect(s.record?.done).toBe(true);
    expect(run(INITIAL, welcome()).s.foreign).toBe(true);
  });

  test('版本沒變，待啟用的種子卻被換掉：停在種子警示，不再送出', () => {
    const { s, fx } = run(
      reload(midway()),
      welcome({ active: null, pending: { commit: 'p9', version: V } }),
    );
    expect(s).toMatchObject({ phase: 'halted', warning: { reason: 'replaced' } });
    expect(s.record?.done).toBe(true);
    expect(sent(fx)).toEqual([]);
  });

  test('紀錄已結束後重新整理，同一期的玩家種子卻變了：停在種子警示', () => {
    const done = run(INITIAL, welcome({ active: null, pending: PENDING }), {
      type: 'seedActivated',
      active: ACTIVE,
    }).s;
    expect(run(reload(done), welcome()).s.phase).toBe('idle'); // 對照組
    const { s } = run(reload(done), welcome({ active: { ...ACTIVE, clientSeed: 'other' } }));
    expect(s.warning).toEqual({ reason: 'clientSeed', server: { ...ACTIVE, clientSeed: 'other' } });
  });
});

describe('核對一局：玩家種子與序號（game-rules §2.3、§4）', () => {
  test('序號一局一局連續：0、1、2', () => {
    let s = ready();
    for (const nonce of [0, 1, 2]) {
      const w = run(s, { type: 'spin' });
      const r = round(spinId(w.fx), { nonce, balanceBefore: s.balance, balanceAfter: s.balance });
      s = run(w.s, { type: 'spinResult', round: r }, { type: 'landed' }).s;
      expect(s.phase).toBe('idle');
    }
    expect(s.seed?.nextNonce).toBe(3);
  });

  test.each([
    ['玩家種子不是這一期的', { clientSeed: 'other' }, 'clientSeed'],
    ['序號跳號', { nonce: 1 }, 'nonce'],
    ['線注被改寫', { lineBet: 2, totalBet: 20, balanceAfter: 4980 }, 'lineBet'],
  ])('結果%s：停在種子警示、不確認，餘額照那一局結算後的值', (_, over: Partial<Round>, why) => {
    const w = run(ready(), { type: 'bet', lineBet: 5 }, { type: 'spin' });
    const id = spinId(w.fx);
    const r = round(id, { lineBet: 5, totalBet: 50, balanceAfter: 4950, ...over });
    const { s, fx } = run(w.s, { type: 'spinResult', round: r });
    expect(s).toMatchObject({ phase: 'halted', halt: 'seed' });
    expect(s.warning).toMatchObject({ reason: 'settled', roundId: id, why, sent: 5 });
    // 畫面要寫出實際扣了多少、贏了多少，不只寫線注。
    expect(s.warning).toMatchObject({ charged: r.totalBet, won: r.totalWin });
    expect(shownBalance(s)).toBe(r.balanceAfter);
    expect(sent(fx)).toEqual([]);
    expect(s.flagged).toEqual(s.warning);
  });

  test('重新整理後提示上次暫停的局；按下一次旋轉就不再提示', () => {
    const w = run(ready(), { type: 'spin' });
    const halted = run(w.s, {
      type: 'spinResult',
      round: round(spinId(w.fx), { clientSeed: 'other' }),
    }).s;
    const back = run(reload(halted), welcome()).s;
    expect(back.flagged).toMatchObject({ reason: 'settled', why: 'clientSeed' });
    expect(back.phase).toBe('idle');
    expect(run(back, { type: 'spin' }).s.flagged).toBeNull();
  });
});

describe('免費遊戲（game-rules §12.4）', () => {
  const sub = (index: number, amount: number): FreeSpin => ({
    index,
    stops: [index, 0, 0, 0, 0],
    window: Array<string>(15).fill('RUBY'),
    wins: amount === 0 ? [] : [{ line: 0, symbol: 'RUBY', count: 5, amount }],
  });
  const bonus = (id: string): Round =>
    round(id, {
      wins: [{ line: 0, symbol: 'CART', count: 3, amount: 125 }],
      freeSpins: [sub(1, 0), sub(2, 300), sub(3, 60)],
      totalWin: 485,
      balanceAfter: 5475,
    });
  /** 按下旋轉、結果是一局有 3 轉免費遊戲的局。 */
  const landing = (r: (id: string) => Round = bonus): State => {
    const { s, fx } = run(ready(), { type: 'spin' });
    const spin = sent(fx)[0];
    return run(s, { type: 'spinResult', round: r(spin?.type === 'spin' ? spin.roundId : '') }).s;
  };

  test('結果一次到齊：基本局停好後依序播完每一轉，不用再按；最後一轉停好才加贏分並確認', () => {
    let s = landing();
    expect(s.stopped).toBe(0);
    expect(canSkip(s)).toBe(false); // 基本局還在轉：和一般的局一樣
    for (let k = 1; k <= 3; k++) {
      const next = run(s, { type: 'landed' });
      s = next.s;
      expect(s.phase).toBe('landing');
      expect(s.stopped).toBe(k);
      expect(next.fx).toEqual([]);
      expect(canSkip(s)).toBe(true);
      expect(blocked(s)).toBe('busy');
      expect(shownBalance(s)).toBe(4990);
      expect(run(s, { type: 'spin' }).fx).toEqual([]);
    }
    const { s: done, fx } = run(s, { type: 'landed' });
    expect(done.phase).toBe('idle');
    expect(shownBalance(done)).toBe(5475);
    expect(sent(fx)).toEqual([{ type: 'ack', roundId: done.round?.roundId }]);
    expect(canSkip(done)).toBe(false);
  });

  test('略過播放：直接回待機、加上總贏分並確認，除了確認不送別的', () => {
    const s = run(landing(), { type: 'landed' }).s; // 基本局停好，接著播第 1 轉
    const { s: done, fx } = run(s, { type: 'skip' });
    expect(done.phase).toBe('idle');
    expect(done.stopped).toBe(4);
    expect(shownBalance(done)).toBe(5475);
    expect(sent(fx)).toEqual([{ type: 'ack', roundId: s.round?.roundId }]);
    expect(run(done, { type: 'landed' }).s).toBe(done); // 略過之後才停好的轉輪不理
  });

  test('基本局還在轉、或這一局沒有免費遊戲：略過沒有作用', () => {
    const s = landing();
    expect(run(s, { type: 'skip' }).s).toBe(s);
    const plain = run(
      landing((id) => round(id)),
      { type: 'landed' },
    ).s;
    expect(plain.phase).toBe('idle');
    expect(canSkip(plain)).toBe(false);
    expect(run(plain, { type: 'skip' }).s).toBe(plain);
  });

  test('播放途中斷線重連：從停在的那一轉接著播，不重播', () => {
    let s = run(landing(), { type: 'landed' }, { type: 'landed' }).s;
    // 伺服器已經結算序號 0 的那一局，重連時帶回的下一個序號是 1。
    s = run(
      s,
      { type: 'down' },
      welcome({ unacked: s.round, active: { ...ACTIVE, nextNonce: 1 } }),
    ).s;
    expect(s.phase).toBe('landing');
    expect(s.stopped).toBe(2);
  });

  test('重新整理後拿回未確認的局：從基本局重播', () => {
    const s = run(INITIAL, welcome({ unacked: bonus('old') })).s;
    expect(s.phase).toBe('landing');
    expect(s.stopped).toBe(0);
  });

  test('畫面上的進度：第幾轉、共幾轉、免費遊戲累計、整局累計', () => {
    const r = bonus('x');
    expect(progress(r, 0)).toEqual({ spin: 0, of: 3, free: 0, total: 125 });
    expect(progress(r, 2)).toEqual({ spin: 2, of: 3, free: 300, total: 425 });
    expect(progress(r, 3)).toEqual({ spin: 3, of: 3, free: 360, total: 485 });
  });
});
