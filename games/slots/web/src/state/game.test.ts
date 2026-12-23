import { describe, expect, test } from 'vitest';
import type { ActiveSeed, MeterState, Round, SeedRecord, ServerMsg } from '../shared/domain';
import {
  INITIAL,
  REPLAY_HOLD_MS,
  blocked,
  GUESSABLE_MIN,
  SENT_LIMIT,
  balancePending,
  canReseed,
  customSeedProblem,
  holdAfterLanding,
  inflightChange,
  knownSeeds,
  resume,
  seedGuess,
  shownBalance,
  step,
} from './game';
import type { Effect, Event, Inflight, SeedGuess, State } from './game';

const V = 'h/1';
const PENDING = { commit: 'p1', version: V };
const ACTIVE: ActiveSeed = { commit: 'p1', clientSeed: 'seed-1', version: V, nextNonce: 0 };
/** 伺服器結算一局就把下一個序號加一（settle）：Welcome 帶回剛結算、還沒確認的那一局時，種子期長這樣。 */
const SETTLED: ActiveSeed = { ...ACTIVE, nextNonce: 1 };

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
    versionId: 'rtp96',
    active: ACTIVE,
    pending: { commit: 'p2', version: V },
    unacked: null,
    meter: null,
    ...over,
  };
}

function round(id: string, over: Partial<Round> = {}): Round {
  return {
    roundId: id,
    titleId: 'neon-orchard',
    versionId: 'rtp96',
    versionHash: 'h',
    rulesVersion: 1,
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
    timeMs: 0,
    values: [],
    subs: [],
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

/** 重新整理：記憶體裡的都沒了，只剩 localStorage 的換種子紀錄、送出過的玩家種子與上次暫停的局。 */
const reload = (s: State): State => ({
  ...INITIAL,
  record: s.record,
  sent: s.sent,
  flagged: s.flagged,
});
const spinId = (fx: Effect[]): string => {
  const m = sent(fx).find((x) => x.type === 'spin');
  return m?.type === 'spin' ? m.roundId : '';
};

const sent = (fx: Effect[]) => fx.flatMap((f) => (f.type === 'send' ? [f.msg] : []));
const ready = () => run(INITIAL, welcome()).s;
/** 在這個瀏覽器啟用的一期（ready() 沒有換種子紀錄，算別處啟用的）。 */
const own = (): State => ({ ...ready(), foreign: false });

describe('進場', () => {
  test('第一次進來：看到承諾之後才產生玩家種子並啟用，啟用前不能轉', () => {
    const { s, fx } = run(INITIAL, welcome({ active: null, pending: PENDING }));
    expect(s.phase).toBe('seeding');
    expect(blocked(s)).toBe('loading');
    expect(sent(fx)).toEqual([{ type: 'activate', clientSeed: 'seed-1', commit: 'p1' }]);
    const done = run(s, { type: 'seedActivated', pending: null, revealed: '', active: ACTIVE }).s;
    expect(done.phase).toBe('idle');
    expect(done.seed).toEqual(ACTIVE);
    expect(blocked(done)).toBeNull();
  });

  test('伺服器啟用的不是我們送的種子：停下來，不自動換', () => {
    const { s } = run(
      INITIAL,
      welcome({ active: null, pending: PENDING }),
      {
        type: 'seedActivated',
        pending: null,
        revealed: '',
        active: { ...ACTIVE, clientSeed: 'other' },
      },
      { type: 'spin' },
    );
    expect(s.phase).toBe('halted');
    expect(s.halt).toBe('seed');
  });

  test('重連後種子期變了或不見了（伺服器重啟）：停下來', () => {
    expect(
      run(ready(), { type: 'down' }, welcome({ active: { ...ACTIVE, commit: 'x' } })).s.warning,
    ).toEqual({ reason: 'epoch', server: { ...ACTIVE, commit: 'x' }, sent: null });
    // 同一期，序號卻比先前小：已結算的局被抹掉了。
    expect(
      run(
        run(ready(), { type: 'down' }, welcome({ active: { ...ACTIVE, nextNonce: 3 } })).s,
        { type: 'down' },
        welcome({ active: { ...ACTIVE, nextNonce: 2 } }),
      ).s.warning,
    ).toEqual({ reason: 'epoch', server: { ...ACTIVE, nextNonce: 2 }, sent: null });
    expect(run(ready(), { type: 'down' }, welcome({ active: null, pending: PENDING })).s.halt).toBe(
      'reset',
    );
  });

  test('種子期的版本和生效版本不同：停下來（第一版不做版本切換）', () => {
    expect(run(INITIAL, welcome({ version: 'h2/1' })).s.halt).toBe('outdated');
  });

  test('有未確認的局：直接呈現它，停輪後確認', () => {
    const r = round('old', { lineBet: 5, totalBet: 50, balanceAfter: 5100, totalWin: 150 });
    const { s } = run(INITIAL, welcome({ unacked: r, active: SETTLED }));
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

  // 慶祝跑分中，贏分還沒揭曉（game-rules §12.3；驗收 c-slots-fx F20）：餘額扣掉還沒揭曉的那一筆，跑完或略過的那一刻才加上去。
  // 只有已經把贏分算進餘額的局（停輪之後）才扣；轉動中與停輪前本來就還沒加贏分，不再扣一次。
  test('還沒揭曉的贏分：停輪後才扣，轉動中與停輪前不重複扣', () => {
    let { s, fx } = run(ready(), { type: 'bet', lineBet: 5 }, { type: 'spin' });
    expect(shownBalance(s, 200)).toBe(4950);
    const spin = sent(fx)[0];
    const id = spin?.type === 'spin' ? spin.roundId : '';
    const r = round(id, { lineBet: 5, totalBet: 50, totalWin: 200, balanceAfter: 5150 });
    ({ s } = run(s, { type: 'spinResult', round: r }));
    expect(shownBalance(s, 200)).toBe(4950);
    ({ s, fx } = run(s, { type: 'landed' }));
    expect(shownBalance(s, 200)).toBe(4950);
    expect(shownBalance(s, 0)).toBe(5150);
    // 只是畫面晚一點寫：積分照樣在停輪時加上，確認也照樣在停輪時送
    expect(s.balance).toBe(5150);
    expect(sent(fx)).toEqual([{ type: 'ack', roundId: id }]);
  });

  // 畫面上的餘額還沒對上帳（§12.3）：主畫面據此在餘額與贏分欄標 aria-busy，部署後的檢查與 e2e 等它變回 false 才讀數字，
  // 不猜演出的時序（lessons L-1610）。轉動中、停輪前、慶祝還沒揭曉都是 true；揭曉之後、沒中的局停輪後是 false。
  test('餘額還沒對上帳：轉動中、停輪前、還沒揭曉都算，揭曉之後與沒中的局不算', () => {
    let { s, fx } = run(ready(), { type: 'bet', lineBet: 5 }, { type: 'spin' });
    expect(balancePending(s, 0)).toBe(true);
    const spin = sent(fx)[0];
    const id = spin?.type === 'spin' ? spin.roundId : '';
    const won = round(id, { lineBet: 5, totalBet: 50, totalWin: 200, balanceAfter: 5150 });
    ({ s } = run(s, { type: 'spinResult', round: won }));
    expect(balancePending(s, 0)).toBe(true);
    ({ s } = run(s, { type: 'landed' }));
    expect(balancePending(s, 200)).toBe(true);
    expect(balancePending(s, 0)).toBe(false);

    // 沒中的局：停輪後畫面和帳上一樣
    ({ s, fx } = run(ready(), { type: 'bet', lineBet: 5 }, { type: 'spin' }));
    const next = sent(fx)[0];
    const id2 = next?.type === 'spin' ? next.roundId : '';
    const lost = round(id2, { lineBet: 5, totalBet: 50, totalWin: 0, balanceAfter: 4950 });
    ({ s } = run(s, { type: 'spinResult', round: lost }, { type: 'landed' }));
    expect(s.phase).toBe('idle');
    expect(balancePending(s, 0)).toBe(false);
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
    expect(s.link).toBe('reconnecting');
    const again = run(s, welcome());
    expect(again.s.phase).toBe('waiting');
    expect(sent(again.fx)).toEqual([first]);
    const id = first?.type === 'spin' ? first.roundId : '';
    expect(run(s, welcome({ unacked: round(id), active: SETTLED })).s.phase).toBe('landing');
  });

  // 資安審查（#98）：核對要用送出時的種子期。Welcome 已經把下一個序號更新成 1，
  // 拿更新後的比，誠實的伺服器帶回的局也會被判成跳號，玩家卡在種子警示。
  test('斷線重連帶回手上這一局：序號和送出時的種子期比，不和 Welcome 更新後的比', () => {
    const { s, fx } = run(ready(), { type: 'spin' }, { type: 'down' });
    const back = run(s, welcome({ unacked: round(spinId(fx)), active: SETTLED })).s;
    expect(back).toMatchObject({ phase: 'landing', warning: null });
    const done = run(back, { type: 'landed' }).s;
    expect(done.phase).toBe('idle');
    expect(done.seed?.nextNonce).toBe(1);
  });

  // 轉到一半斷線再重連是最常見的恢復路徑：帶回的就是手上這一局時，一樣要和送出的請求比。
  test.each([
    ['重連的 Welcome', (_id: string, r: Round): Event => welcome({ unacked: r, active: SETTLED })],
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
      code: 'limited',
      retryAfterMs: 2500,
      balance: 0,
      unseen: null,
    });
    expect(busy.s.phase).toBe('waiting');
    expect(busy.fx).toEqual([{ type: 'timeoutIn', ms: 2500 }]);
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
  state: 'sent',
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

  test('啟用完成，紀錄記為已啟用', () => {
    const s = run(INITIAL, welcome({ active: null, pending: PENDING }), {
      type: 'seedActivated',
      pending: null,
      revealed: '',
      active: ACTIVE,
    }).s;
    expect(s.record).toEqual({ ...REC, state: 'activated' });
    expect(s.foreign).toBe(false);
  });

  test.each([
    ['玩家種子', { ...ACTIVE, clientSeed: 'other' }],
    ['版本組合', { ...ACTIVE, version: 'h9/1' }],
  ])('SeedActivated 帶回的%s和送出的不同：停在種子警示', (_, active) => {
    const s = run(INITIAL, welcome({ active: null, pending: PENDING }), {
      type: 'seedActivated',
      pending: null,
      revealed: '',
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
    expect(s.record?.state).toBe('activated');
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

  // D-2026-12-09-C-05：第一次進場的請求還沒有結果，重連卻帶回另一期，不當成「別處啟用」。
  // 伺服器看過這個瀏覽器的玩家種子之後，可以改用自己挑的另開一期（資安審查的探針）。
  const elsewhere = { ...ACTIVE, commit: 'p0', clientSeed: 'elsewhere' };
  test.each([
    ['同一頁重連', sameTab],
    ['重新整理', reload],
  ])(
    '第一次進場，%s後帶回另一期：停在種子警示（種子期不一致），不送出、不收下那一期',
    (_, after) => {
      const { s, fx } = run(after(midway()), welcome({ active: elsewhere, balance: 777 }));
      // 不收下伺服器的那一期當成這一頁的種子期（收下了，同一頁再重連就會照一般核對放行）；
      // 積分以伺服器為準，對話框列的是伺服器這次說的餘額。
      expect(s).toMatchObject({ phase: 'halted', halt: 'seed', seed: null, foreign: false });
      expect(shownBalance(s)).toBe(777);
      expect(s.warning).toEqual({ reason: 'epoch', server: elsewhere, sent: 'seed-1' });
      // 紀錄記著伺服器另開了一期：伺服器有過這個玩家的種子期，之後說沒有就是重設（探針 3）。
      expect(s.record?.state).toBe('diverted');
      expect(sent(fx)).toEqual([]);
    },
  );

  test('看過警示再重新整理：照一般核對只標示「不是在這個瀏覽器啟用的」', () => {
    const warned = run(reload(midway()), welcome({ active: elsewhere })).s;
    const { s } = run(reload(warned), welcome({ active: elsewhere }));
    expect(s).toMatchObject({ phase: 'idle', foreign: true, seed: elsewhere });
  });

  test('送出前這個瀏覽器已經有一期（換種子途中），帶回第三期：別處啟用，只標示（第一版走不到，釘住目標設計）', () => {
    const changing = { ...INITIAL, record: { ...REC, before: 'p0' } };
    const third = { ...ACTIVE, commit: 'p7', clientSeed: 'elsewhere' };
    const { s } = run(changing, welcome({ active: third }));
    expect(s).toMatchObject({ phase: 'idle', foreign: true, seed: third });
    expect(s.record?.state).toBe('closed');
  });

  test('這個瀏覽器沒有紀錄（別的裝置啟用的）：只標示，不擋', () => {
    expect(run(INITIAL, welcome())).toMatchObject({ s: { phase: 'idle', foreign: true } });
  });

  // #107 程式審查：「紀錄已結束」不等於「啟用過」。第一次進場停下的那一刻伺服器沒有種子期（沒有待啟用、待啟用被換掉、
  // 版本變了），之後伺服器說沒有種子期，是和第一次進場一樣的狀態，不是重設：直接照第一次進場啟用，不顯示「積分已經重設」。
  // 伺服器另開一期（C-05）不在這裡：那一刻伺服器有種子期，見下一組（探針 3）。
  test.each([
    [
      '同版本換掉待啟用種子',
      welcome({ active: null, pending: { commit: 'p2', version: V } }),
      'replaced',
    ],
    [
      '換新版本',
      welcome({ active: null, pending: { commit: 'p2', version: 'h9/1' }, version: 'h9/1' }),
      'outdated',
    ],
    ['沒有待啟用種子', welcome({ active: null, pending: null }), 'missing'],
  ])(
    '第一次進場送出後斷線、重新整理，%s而停下；再重新整理、伺服器沒有種子期：照第一次進場啟用，不是重設',
    (_, first, why) => {
      const stopped = run(reload(midway()), first).s;
      expect(stopped.phase).toBe('halted');
      expect(stopped.halt === 'seed' ? stopped.warning?.reason : stopped.halt).toBe(why);
      const { s, fx } = runWith(
        otherSeeds,
        reload(stopped),
        welcome({ active: null, pending: { commit: 'p9', version: V } }),
      );
      expect(s).toMatchObject({ phase: 'seeding', halt: null });
      expect(sent(fx)).toEqual([{ type: 'activate', clientSeed: 'seed-new', commit: 'p9' }]);
    },
  );

  // #107 數學審查第二輪（探針 3）：伺服器另開一期時，伺服器確實有過這個玩家的種子期，玩家看過警示、重新整理後
  // 還能在那一期下注。之後伺服器說沒有種子期是測試版重設：停在重設、餘額照伺服器，不靜默啟用。
  const diverted = { ...ACTIVE, commit: 'p0', clientSeed: 'elsewhere' };
  const warnedDiverted = () => {
    const s = run(reload(midway()), welcome({ active: diverted })).s;
    expect(s.warning).toMatchObject({ reason: 'epoch' });
    return s;
  };
  const playedOnDiverted = () => {
    const idle = run(reload(warnedDiverted()), welcome({ active: diverted })).s;
    expect(idle).toMatchObject({ phase: 'idle', foreign: true, seed: diverted });
    const w = run(idle, { type: 'spin' });
    const r = round(spinId(w.fx), { commit: 'p0', clientSeed: 'elsewhere' });
    const s = run(w.s, { type: 'spinResult', round: r }, { type: 'landed' }).s;
    expect(s).toMatchObject({ phase: 'idle', balance: 4990 });
    return s;
  };
  test.each([
    ['看過警示就重新整理', () => reload(warnedDiverted())],
    ['重新整理、在那一期玩了一局，再重新整理', () => reload(playedOnDiverted())],
    ['重新整理、在那一期玩了一局，同一頁重連', () => run(playedOnDiverted(), { type: 'down' }).s],
  ])(
    '伺服器另開一期，%s後伺服器沒有種子期：停在重設、餘額照伺服器、清掉紀錄與別處啟用的標示，不送出',
    (_, start) => {
      const { s, fx } = run(
        start(),
        welcome({ active: null, pending: { commit: 'p9', version: V }, balance: 777 }),
      );
      expect(s).toMatchObject({
        phase: 'halted',
        halt: 'reset',
        record: null,
        seed: null,
        foreign: false,
      });
      expect(shownBalance(s)).toBe(777);
      expect(sent(fx)).toEqual([]);
    },
  );

  // D-2026-12-09-C-04：伺服器沒有種子期、這個瀏覽器卻啟用過（測試版重設了積分，C-02）。三條路收成一個出口：
  // 停下顯示重設、清掉換種子紀錄；玩家照畫面重新整理後照第一次進場啟用，不會再看到一次重設。
  const activated = () =>
    run(INITIAL, welcome({ active: null, pending: PENDING }), {
      type: 'seedActivated',
      pending: null,
      revealed: '',
      active: ACTIVE,
    }).s;
  // 上次暫停的局的提示：說「餘額已照這個結果記帳」，重設之後不成立。
  const paused = () => {
    const w = run(ready(), { type: 'spin' });
    const f = run(w.s, { type: 'spinResult', round: round(spinId(w.fx), { clientSeed: 'other' }) })
      .s.flagged;
    expect(f).not.toBeNull();
    return f;
  };
  test.each([
    ['同一頁重連', () => run(activated(), { type: 'down' }).s],
    ['重新整理後（紀錄是已啟用）', () => reload(activated())],
    ['換種子中斷線（送出前有一期）', () => ({ ...INITIAL, record: { ...REC, before: 'p0' } })],
  ])(
    '%s，伺服器卻說沒有已啟用的種子期：停下顯示重設、清掉紀錄與暫停的局，餘額照伺服器，不送出',
    (_, start) => {
      const { s, fx } = run(
        { ...start(), flagged: paused() },
        welcome({ active: null, pending: { commit: 'p9', version: V }, balance: 777 }),
      );
      expect(s).toMatchObject({ phase: 'halted', halt: 'reset', record: null, flagged: null });
      // 積分已經重設：畫面上的餘額是伺服器這次說的，不是重設前的 5,000。
      expect(shownBalance(s)).toBe(777);
      expect(sent(fx)).toEqual([]);
      // 照畫面重新整理：沒有紀錄，照第一次進場以新的玩家種子啟用。
      const again = runWith(
        otherSeeds,
        reload(s),
        welcome({ active: null, pending: { commit: 'p9', version: V } }),
      );
      expect(again.s.phase).toBe('seeding');
      expect(sent(again.fx)).toEqual([{ type: 'activate', clientSeed: 'seed-new', commit: 'p9' }]);
    },
  );

  test('憑證失效、換了訪客（main.ts 送的重設）也從同一個出口停下：清掉換種子紀錄與暫停的局', () => {
    const s = run({ ...activated(), flagged: paused() }, { type: 'halt', reason: 'reset' }).s;
    expect(s).toMatchObject({
      phase: 'halted',
      halt: 'reset',
      record: null,
      seed: null,
      flagged: null,
    });
  });

  test('第一次進場重送途中伺服器多出一期，再斷線又帶回另一期：警示帶著送出的玩家種子', () => {
    const other = { ...ACTIVE, commit: 'p5', clientSeed: 'x' };
    // 待啟用仍是期望的承諾：照重送，這一頁暫時記住伺服器說的那一期。
    const resent = run(reload(midway()), welcome({ active: other, pending: PENDING }));
    expect(resent.s).toMatchObject({ phase: 'seeding', seed: other });
    const third = { ...ACTIVE, commit: 'p6', clientSeed: 'y' };
    const { s } = run(resent.s, { type: 'down' }, welcome({ active: third, pending: null }));
    expect(s.warning).toEqual({ reason: 'epoch', server: third, sent: 'seed-1' });
  });

  test('版本沒變，待啟用的種子卻被換掉：停在種子警示，不再送出', () => {
    const { s, fx } = run(
      reload(midway()),
      welcome({ active: null, pending: { commit: 'p9', version: V } }),
    );
    expect(s).toMatchObject({ phase: 'halted', warning: { reason: 'replaced' } });
    expect(s.record?.state).toBe('closed');
    expect(sent(fx)).toEqual([]);
  });

  // 資安審查（#98）：這幾支原本有的走不到（版本檢查排在前面，先停成「遊戲更新了」），有的沒有測試。
  // 第一版的紀錄「送出前的已啟用承諾」一定是空的（沒有玩家主動換種子，C-02）；不是空的那兩列用手寫的紀錄，
  // 給之後補上換種子時用。
  const V2 = 'h9/1';
  const P0 = { ...ACTIVE, commit: 'p0', clientSeed: 'seed-0' };
  const changing = (): State => ({ ...INITIAL, record: { ...REC, before: 'p0' } });
  test.each([
    [
      '伺服器沒有已啟用、也沒有待啟用的種子',
      reload(midway()),
      { active: null, pending: null },
      'missing',
    ],
    [
      '已啟用的仍是送出前那一期，沒有待啟用的種子',
      changing(),
      { active: P0, pending: null },
      'missing',
    ],
    [
      '版本沒變，待啟用的種子卻被換掉',
      reload(midway()),
      { active: null, pending: { commit: 'p9', version: V } },
      'replaced',
    ],
    [
      '送出前有一期，伺服器卻說沒有已啟用的種子期',
      changing(),
      { active: null, pending: { commit: 'p9', version: V } },
      'reset',
    ],
    [
      '版本切換換掉了待啟用的種子',
      reload(midway()),
      { active: null, pending: { commit: 'p9', version: V2 }, version: V2 },
      'outdated',
    ],
  ])(
    '換種子中斷線，%s：照 §2.2 第 1.1 步停下、不送出',
    (_, s: State, over: Partial<ServerMsg & { type: 'welcome' }>, why) => {
      const { s: after, fx } = run(s, welcome(over));
      expect(after.phase).toBe('halted');
      if (why === 'reset' || why === 'outdated') expect(after.halt).toBe(why);
      else expect(after.warning).toEqual({ reason: why });
      // 重設清掉紀錄（C-04），其他記為沒有啟用就結束。
      if (why === 'reset') expect(after.record).toBeNull();
      else expect(after.record?.state).toBe('closed');
      expect(sent(fx)).toEqual([]);
    },
  );

  test('第一次進場，伺服器沒有已啟用、也沒有待啟用的種子：停在種子警示（沒有可以啟用的種子）', () => {
    const { s, fx } = run(INITIAL, welcome({ active: null, pending: null }));
    expect(s).toMatchObject({ phase: 'halted', halt: 'seed', warning: { reason: 'missing' } });
    expect(sent(fx)).toEqual([]);
  });

  // 審查建議 5：種子的問題要照實報，不被同時發生的版本切換蓋成「遊戲更新了」。
  test.each([
    ['換種子中斷線後', () => reload(midway())],
    [
      '紀錄是已啟用時重新整理',
      () =>
        reload(
          run(INITIAL, welcome({ active: null, pending: PENDING }), {
            type: 'seedActivated',
            pending: null,
            revealed: '',
            active: ACTIVE,
          }).s,
        ),
    ],
  ])('%s，玩家種子被換、生效版本也變了：報玩家種子不符，不是遊戲更新了', (_, start) => {
    const active = { ...ACTIVE, clientSeed: 'other' };
    const { s } = run(start(), welcome({ active, version: V2 }));
    expect(s).toMatchObject({ phase: 'halted', halt: 'seed' });
    expect(s.warning).toEqual({ reason: 'clientSeed', server: active });
  });

  test('同一頁重連，種子期變了、生效版本也變了：報種子期不一致，不是遊戲更新了', () => {
    const active = { ...ACTIVE, commit: 'x' };
    const { s } = run(ready(), { type: 'down' }, welcome({ active, version: V2 }));
    expect(s.warning).toEqual({ reason: 'epoch', server: active, sent: null });
  });

  test('種子都沒問題、只有版本和生效版本不同：照舊停下並說遊戲更新了', () => {
    expect(run(reload(midway()), welcome({ version: V2 })).s.halt).toBe('outdated');
    expect(
      run(INITIAL, welcome({ active: null, pending: { commit: 'p1', version: V2 } })).s.halt,
    ).toBe('outdated');
  });

  test('紀錄是已啟用時重新整理，同一期的玩家種子卻變了：停在種子警示', () => {
    const done = run(INITIAL, welcome({ active: null, pending: PENDING }), {
      type: 'seedActivated',
      pending: null,
      revealed: '',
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

describe('重新整理時記得待決的局（game-rules §2.1 sessionStorage、§2.2 第 2、3 步、§2.4）', () => {
  /** 送出一局後重新整理：記憶體只剩 localStorage 的兩樣與 sessionStorage 的待決局。 */
  function sentThenReload(over: Partial<State> = {}): { s: State; p: Inflight; id: string } {
    const before = run(ready(), { type: 'bet', lineBet: 5 });
    const { s: sent1 } = run(before.s, { type: 'spin' });
    const p = inflightChange(before.s, sent1);
    if (p === undefined || p === null) throw new Error('送出時沒有存待決的局');
    const req = p.request;
    return { s: resume({ ...reload(sent1), ...over }, p), p, id: req.roundId };
  }

  test('送出時存下待決的局：請求本身、送出時的種子期與總押注倍數', () => {
    const before = run(ready(), { type: 'bet', lineBet: 5 }).s;
    const after = run(before, { type: 'spin' }).s;
    const p = inflightChange(before, after);
    expect(p).toEqual({ request: after.request, seed: ACTIVE, betUnits: 10 });
  });

  test('伺服器沒有這一局：以同一局號、同一線注重送，不產生新的局號', () => {
    const { s, id } = sentThenReload();
    expect(s.phase).toBe('loading');
    expect(shownBalance(s)).toBe(0); // 還沒收到 Welcome：不顯示負的餘額
    const { s: back, fx } = run(s, welcome());
    expect(back.phase).toBe('waiting');
    expect(sent(fx)).toEqual([{ type: 'spin', roundId: id, lineBet: 5, commit: 'p1' }]);
    expect(shownBalance(back)).toBe(4950);
  });

  test('伺服器已結算這一局：照送出時的種子期核對後呈現，序號不和 Welcome 更新後的比', () => {
    const { s, id } = sentThenReload();
    const r = round(id, { lineBet: 5, totalBet: 50 });
    const back = run(s, welcome({ unacked: r, active: SETTLED })).s;
    expect(back).toMatchObject({ phase: 'landing', warning: null, round: r });
  });

  // 播放途中重新整理：結果已經結算，重連後直接顯示最後的盤面與總贏分，不從頭再演一次（§12.4–§12.6、§2.2 第 2.2 步）。
  // 舊的呈現只有「照常演出」和「補看」兩種，接回的局落進照常演出，追加流程整段重播（L-1604）。
  test('接回的局（重新整理前送出、Welcome 帶回）：直接呈現，不是照常演出也不是補看；演出結束送確認、清掉待決的局', () => {
    const { s, id } = sentThenReload();
    const r = round(id, { lineBet: 5, totalBet: 50 });
    const back = run(s, welcome({ unacked: r, active: SETTLED })).s;
    expect(back).toMatchObject({ phase: 'landing', round: r, playback: 'resumed', held: null });
    expect(holdAfterLanding(back)).toBe(0);
    const done = run(back, { type: 'landed' });
    expect(sent(done.fx)).toEqual([{ type: 'ack', roundId: id }]);
    expect(done.s).toMatchObject({ phase: 'idle', presented: id });
    expect(inflightChange(back, done.s)).toBeNull();
    // 下一局照常演出。
    const next = run(done.s, { type: 'spin' });
    const r2 = round(spinId(next.fx), { lineBet: 5, totalBet: 50, nonce: 1 });
    expect(run(next.s, { type: 'spinResult', round: r2 }).s.playback).toBe('live');
  });

  test('重新整理後伺服器沒有這一局、重送才拿到結果：照常演出（玩家還沒看過這一局的結果）', () => {
    const { s, id } = sentThenReload();
    const waiting = run(s, welcome()).s;
    const r = round(id, { lineBet: 5, totalBet: 50 });
    expect(run(waiting, { type: 'spinResult', round: r }).s).toMatchObject({
      phase: 'landing',
      playback: 'live',
    });
    // 重送之後斷線、重連的 Welcome 才帶回它：一樣是玩家還沒看過的，照常演出。
    const again = run(waiting, { type: 'down' }, welcome({ unacked: r, active: SETTLED })).s;
    expect(again).toMatchObject({ phase: 'landing', round: r, playback: 'live' });
  });

  test('伺服器帶回的這一局被改寫（線注不同）：重新整理後一樣停在種子警示，不確認', () => {
    const { s, id } = sentThenReload();
    const bad = run(
      s,
      welcome({ unacked: round(id, { lineBet: 1, totalBet: 10 }), active: SETTLED }),
    );
    expect(bad.s).toMatchObject({ phase: 'halted', halt: 'seed' });
    expect(bad.s.warning).toMatchObject({ reason: 'settled', why: 'lineBet' });
    expect(sent(bad.fx)).toEqual([]);
  });

  test('伺服器說沒有種子期（測試版重設）：停在重設，不重送', () => {
    const { s } = sentThenReload();
    const { s: back, fx } = run(s, welcome({ active: null, pending: PENDING }));
    expect(back.halt).toBe('reset');
    expect(sent(fx)).toEqual([]);
  });

  test('什麼時候存、什麼時候清：重送與呈現中保留；停輪、被拒、停下就清掉', () => {
    const idle = ready();
    const waiting = run(idle, { type: 'spin' }).s;
    const id = waiting.request?.type === 'spin' ? waiting.request.roundId : '';
    expect(inflightChange(idle, waiting)).not.toBeNull();
    // 重送同一個請求：不重存（送出時的種子期不被重連後的 Welcome 蓋掉）。
    const resent = run(waiting, { type: 'timeout' }).s;
    expect(inflightChange(waiting, resent)).toBeUndefined();
    const reconnected = run(waiting, { type: 'down' }, welcome()).s;
    expect(inflightChange(waiting, reconnected)).toBeUndefined();
    // 有結果、還在停輪：保留，重新整理後 Welcome 帶回的局還能核對。
    const landing = run(waiting, { type: 'spinResult', round: round(id) }).s;
    expect(landing.phase).toBe('landing');
    expect(inflightChange(waiting, landing)).toBeUndefined();
    expect(inflightChange(landing, run(landing, { type: 'landed' }).s)).toBeNull();
    const rejected = run(waiting, {
      type: 'rejected',
      roundId: id,
      code: 'insufficient',
      retryAfterMs: 0,
      balance: 3,
      unseen: null,
    }).s;
    expect(inflightChange(waiting, rejected)).toBeNull();
    // 停下的路徑清掉：重新整理後不會一再重送同一個被拒的請求（D-2026-12-09-C-03 決定 2）。
    expect(inflightChange(waiting, run(waiting, { type: 'versionChanged' }).s)).toBeNull();
    // 沒有請求、也不在呈現：不動。
    expect(inflightChange(idle, run(idle, { type: 'bet', lineBet: 5 }).s)).toBeUndefined();
  });
});

describe('補看：斷線期間完成的局（舊版 §2.1 補看、§2.2 第 2.3 步；#85 U3）', () => {
  const unseen = (id: string, u: Round, balance = 4990): Event => ({
    type: 'rejected',
    roundId: id,
    code: 'unseen',
    retryAfterMs: 0,
    balance,
    unseen: u,
  });

  test('旋轉被「還有沒看過的局」擋下：先補看那一局、標成補看，演出結束才確認它並以同一局號重送', () => {
    const { s, fx } = run(ready(), { type: 'bet', lineBet: 5 }, { type: 'spin' });
    const id = spinId(fx);
    const other = round('other', { nonce: 0 });
    const back = run(s, unseen(id, other));
    expect(back.s).toMatchObject({
      phase: 'landing',
      round: other,
      playback: 'replay',
      request: null,
    });
    expect(sent(back.fx)).toEqual([]); // 演出結束前不確認、不重送
    const done = run(back.s, { type: 'landed' });
    expect(sent(done.fx)).toEqual([
      { type: 'ack', roundId: 'other' },
      { type: 'spin', roundId: id, lineBet: 5, commit: 'p1' },
    ]);
    expect(done.s).toMatchObject({ phase: 'waiting', presented: 'other', balance: 4990 });
    // 重送的這一局排在補看的那一局之後：序號推到它之後，誠實的結果不誤報。
    const r = round(id, { lineBet: 5, totalBet: 50, nonce: 1 });
    expect(run(done.s, { type: 'spinResult', round: r }).s).toMatchObject({
      phase: 'landing',
      playback: 'live',
      warning: null,
    });
  });

  test('附帶的局就是最後一個已呈現的局（確認沒送到）：不重播，只送確認再重送', () => {
    const first = run(ready(), { type: 'spin' });
    const shown = round(spinId(first.fx));
    const s0 = run(first.s, { type: 'spinResult', round: shown }, { type: 'landed' }).s;
    expect(s0.presented).toBe(shown.roundId);
    const { s, fx } = run(s0, { type: 'spin' });
    const id = spinId(fx);
    const back = run(s, unseen(id, shown));
    expect(back.s).toMatchObject({ phase: 'waiting', playback: 'live' });
    expect(sent(back.fx)).toEqual([
      { type: 'ack', roundId: shown.roundId },
      { type: 'spin', roundId: id, lineBet: 1, commit: 'p1' },
    ]);
  });

  test('重連的 Welcome 帶回別的局、手上還有待決的局：補看，演出結束後以同一局號重送', () => {
    const { s, fx } = run(ready(), { type: 'spin' }, { type: 'down' });
    const id = spinId(fx);
    const other = round('other');
    const back = run(s, welcome({ unacked: other, active: SETTLED })).s;
    expect(back).toMatchObject({ phase: 'landing', playback: 'replay', round: other });
    const done = run(back, { type: 'landed' });
    expect(sent(done.fx)).toEqual([
      { type: 'ack', roundId: 'other' },
      { type: 'spin', roundId: id, lineBet: 1, commit: 'p1' },
    ]);
  });

  test('重新整理後沒有待決的局、Welcome 帶回未確認的局：補看，演出結束回待機，不送任何旋轉', () => {
    const back = run(INITIAL, welcome({ unacked: round('old'), active: SETTLED })).s;
    expect(back).toMatchObject({ phase: 'landing', playback: 'replay' });
    const done = run(back, { type: 'landed' });
    expect(done.s).toMatchObject({ phase: 'idle', playback: 'replay', presented: 'old' });
    expect(sent(done.fx)).toEqual([{ type: 'ack', roundId: 'old' }]);
    // 下一局照常演出，不再是補看。
    const next = run(done.s, { type: 'spin' });
    const r = round(spinId(next.fx), { nonce: 1 });
    expect(run(next.s, { type: 'spinResult', round: r }).s.playback).toBe('live');
  });

  test('同一頁重連、帶回的就是手上這一局：照常演出（還沒看過結果），不是補看也不是接回', () => {
    const { s, fx } = run(ready(), { type: 'spin' }, { type: 'down' });
    const back = run(s, welcome({ unacked: round(spinId(fx)), active: SETTLED })).s;
    expect(back).toMatchObject({ phase: 'landing', playback: 'live' });
  });

  // #192 審查：補看完還有待決的局要重送時，補看的局先停 1.5 秒再轉下一局（補看的演出）。
  test('停多久：補看完要重送待決的局才停 1.5 秒；沒有待決的局、或不是補看，演出完馬上往下', () => {
    expect(REPLAY_HOLD_MS).toBe(1500);
    const { s, fx } = run(ready(), { type: 'spin' });
    const back = run(s, unseen(spinId(fx), round('other'))).s;
    expect(back.playback).toBe('replay');
    expect(back.held).not.toBeNull();
    expect(holdAfterLanding(back)).toBe(REPLAY_HOLD_MS);
    const alone = run(INITIAL, welcome({ unacked: round('old'), active: SETTLED })).s;
    expect(alone).toMatchObject({ playback: 'replay', held: null });
    expect(holdAfterLanding(alone)).toBe(0);
    const first = run(ready(), { type: 'spin' });
    const live = run(first.s, { type: 'spinResult', round: round(spinId(first.fx)) }).s;
    expect(live).toMatchObject({ phase: 'landing', playback: 'live' });
    expect(holdAfterLanding(live)).toBe(0);
  });

  test('補看途中停下：待決的局一起放棄，不重送', () => {
    const { s, fx } = run(ready(), { type: 'spin' });
    const back = run(s, unseen(spinId(fx), round('other'))).s;
    const stopped = run(back, { type: 'halt', reason: 'replaced' });
    expect(stopped.s.phase).toBe('halted');
    expect(inflightChange(back, stopped.s)).toBeNull();
  });
});

describe('伺服器忙碌與限流的退避（game-rules §16、舊版 §2.1；#85 G2）', () => {
  const busy = (id: string, code: 'busy' | 'limited' = 'busy', retryAfterMs = 0): Event => ({
    type: 'rejected',
    roundId: id,
    code,
    retryAfterMs,
    balance: 0,
    unseen: null,
  });

  test('連續忙碌：1、2、4 秒後以同一局號重送，第 4 次才重建連線；確認中的次數不動', () => {
    let { s, fx } = run(ready(), { type: 'spin' });
    const id = spinId(fx);
    const first = sent(fx)[0];
    for (const ms of [1000, 2000, 4000]) {
      ({ s, fx } = run(s, busy(id)));
      expect(fx).toEqual([{ type: 'timeoutIn', ms }]);
      expect(s).toMatchObject({ phase: 'waiting', tries: 0 });
      ({ s, fx } = run(s, { type: 'timeout' }));
      expect(sent(fx)).toEqual([first]);
      expect(fx).toContainEqual({ type: 'timeoutIn', ms: 5000 });
    }
    ({ fx } = run(s, busy(id)));
    expect(fx).toEqual([{ type: 'reconnect' }]);
  });

  test('限流照附帶的時間，和忙碌共用次數', () => {
    let { s, fx } = run(ready(), { type: 'spin' });
    const id = spinId(fx);
    ({ s, fx } = run(s, busy(id, 'limited', 2500)));
    expect(fx).toEqual([{ type: 'timeoutIn', ms: 2500 }]);
    ({ s } = run(s, { type: 'timeout' }));
    ({ fx } = run(s, busy(id)));
    expect(fx).toEqual([{ type: 'timeoutIn', ms: 2000 }]);
  });

  // #192 審查：伺服器帶 0 時不能連續重送三次；伺服器的限流來自換種子，最長 60 秒，再長就是錯的值，不讓玩家乾等。
  test.each([
    [0, 1000],
    [-5, 1000],
    [700, 1000],
    [2500, 2500],
    [60_000, 60_000],
    [120_000, 60_000],
  ])('限流附帶 %i 毫秒：等 %i 毫秒（夾在 1 到 60 秒）', (got, want) => {
    const { s, fx } = run(ready(), { type: 'spin' });
    expect(run(s, busy(spinId(fx), 'limited', got)).fx).toEqual([{ type: 'timeoutIn', ms: want }]);
  });

  test('限流也算進三次：用完之後再被限流就重建連線，不再等', () => {
    let { s, fx } = run(ready(), { type: 'spin' });
    const id = spinId(fx);
    for (let i = 0; i < 3; i++) ({ s } = run(s, busy(id, 'limited', 700), { type: 'timeout' }));
    ({ fx } = run(s, busy(id, 'limited', 700)));
    expect(fx).toEqual([{ type: 'reconnect' }]);
  });

  test('退避和確認中分開計數：確認中重送過兩次，退避照樣有三次', () => {
    let s = run(ready(), { type: 'spin' }, { type: 'timeout' }, { type: 'timeout' }).s;
    let fx: Effect[];
    const id = s.request?.type === 'spin' ? s.request.roundId : '';
    expect(s.tries).toBe(2);
    for (const ms of [1000, 2000, 4000]) {
      ({ s, fx } = run(s, busy(id)));
      expect(fx).toEqual([{ type: 'timeoutIn', ms }]);
      ({ s } = run(s, { type: 'timeout' }));
    }
    expect(s.tries).toBe(2);
    // 退避重送之後再沒有回應：確認中照它自己的次數走，第 3 次重送後才重建連線。
    ({ s, fx } = run(s, { type: 'timeout' }));
    expect(fx).toContainEqual({ type: 'timeoutIn', ms: 5000 });
    ({ fx } = run(s, { type: 'timeout' }));
    expect(fx).toEqual([{ type: 'reconnect' }]);
  });

  test('重連的 Welcome 把兩個次數歸零', () => {
    let { s, fx } = run(ready(), { type: 'spin' });
    const id = spinId(fx);
    ({ s } = run(s, busy(id), { type: 'timeout' }, busy(id), { type: 'down' }, welcome()));
    ({ fx } = run(s, busy(id)));
    expect(fx).toEqual([{ type: 'timeoutIn', ms: 1000 }]);
  });

  test('換種子中也一樣退避', () => {
    const s = run(INITIAL, welcome({ active: null, pending: PENDING })).s;
    const { s: s2, fx } = run(s, busy(''));
    expect(s2.phase).toBe('seeding');
    expect(fx).toEqual([{ type: 'timeoutIn', ms: 1000 }]);
    expect(sent(run(s2, { type: 'timeout' }).fx)).toEqual([
      { type: 'activate', clientSeed: 'seed-1', commit: 'p1' },
    ]);
  });
});

describe('連線狀態與能不能按旋轉（game-rules §12.1 條件 2；#85 U2）', () => {
  const link = (status: 'ok' | 'unstable' | 'offline'): Event => ({ type: 'link', status });

  test('Welcome 是正常；斷線是重連中；連著但太久沒收到是不穩；自動重連用完是離線', () => {
    expect(INITIAL.link).toBe('reconnecting');
    const s = ready();
    expect(s.link).toBe('ok');
    expect(run(s, { type: 'down' }).s.link).toBe('reconnecting');
    expect(run(s, link('unstable')).s.link).toBe('unstable');
    expect(run(s, link('unstable'), link('ok')).s.link).toBe('ok');
    expect(run(s, { type: 'down' }, link('offline')).s.link).toBe('offline');
    expect(run(s, { type: 'down' }, link('offline'), welcome()).s.link).toBe('ok');
  });

  test('重連中收到「正常」不算數：要等 Welcome 才回正常', () => {
    expect(run(ready(), { type: 'down' }, link('ok')).s.link).toBe('reconnecting');
  });

  test.each([
    ['不穩', [link('unstable')], 'unstable'],
    ['重連中', [{ type: 'down' }], 'reconnecting'],
    ['離線', [{ type: 'down' }, link('offline')], 'offline'],
  ] as const)('%s：旋轉鍵停用，按了也不送', (_, events, why) => {
    const s = run(ready(), ...events).s;
    expect(blocked(s)).toBe(why);
    expect(run(s, { type: 'spin' }).fx).toEqual([]);
  });

  test('轉動中變成不穩：這一局照常完成，不中斷', () => {
    const { s, fx } = run(ready(), { type: 'spin' }, link('unstable'));
    expect(s.phase).toBe('waiting');
    expect(run(s, { type: 'spinResult', round: round(spinId(fx)) }).s.phase).toBe('landing');
  });

  test('登入失敗記下原因，連上之後清掉', () => {
    const s = run(INITIAL, { type: 'loginError', reason: 'network' }).s;
    expect(s.loginError).toBe('network');
    expect(run(s, { type: 'loginError', reason: '' }).s.loginError).toBe('');
    expect(run(s, welcome()).s.loginError).toBe('');
  });
});

describe('玩家換種子（game-rules §2.1「要求換種子」、§2.3 第 1、2 點、D-2026-12-11-C-01）', () => {
  /** 依序產生指定的玩家種子。 */
  const seeds = (...list: string[]) => {
    let i = 0;
    return { roundId: () => `r${++n}`, clientSeed: () => list[i++] ?? 'seed-x' };
  };
  const activate = (clientSeed: string, commit: string) => ({
    type: 'activate',
    clientSeed,
    commit,
  });
  const NEXT: ActiveSeed = { commit: 'p2', clientSeed: 'seed-new', version: V, nextNonce: 0 };
  const REVEALED = 'ab'.repeat(32);

  test('待機時換種子：以新的玩家種子啟用記住的待啟用種子，送出的同一步寫好紀錄', () => {
    const s0 = ready();
    expect(canReseed(s0)).toBe(true);
    const { s, fx } = runWith(otherSeeds, s0, { type: 'reseed' });
    expect(s.phase).toBe('seeding');
    expect(blocked(s)).toBe('loading');
    expect(sent(fx)).toEqual([activate('seed-new', 'p2')]);
    expect(s.record).toEqual({
      commit: 'p2',
      clientSeed: 'seed-new',
      version: V,
      before: 'p1',
      state: 'sent',
    } satisfies SeedRecord);
  });

  test('啟用完成：換成新的一期與下一個待啟用的種子，記下揭露的舊伺服器種子', () => {
    const { s } = runWith(
      otherSeeds,
      own(),
      { type: 'reseed' },
      {
        type: 'seedActivated',
        active: NEXT,
        pending: { commit: 'p3', version: V },
        revealed: REVEALED,
      },
    );
    expect(s.phase).toBe('idle');
    expect(s.seed).toEqual(NEXT);
    expect(s.pending).toEqual({ commit: 'p3', version: V });
    // 上一期的玩家種子一起記下：驗算第 6 步拿它比紀錄頁上那一期的局（§9）
    expect(s.revealed).toEqual({ commit: 'p1', serverSeed: REVEALED, clientSeed: 'seed-1' });
    expect(s.record?.state).toBe('activated');
    expect(s.foreign).toBe(false);
    expect(blocked(s)).toBeNull();
  });

  test('驗算時用得到的玩家種子：這一期、上一期與換種子紀錄', () => {
    const s: State = {
      ...own(),
      revealed: { commit: 'p0', serverSeed: REVEALED, clientSeed: 'seed-0' },
      record: { commit: 'p2', clientSeed: 'seed-2', version: V, before: 'p1', state: 'sent' },
    };
    expect(knownSeeds(s)).toEqual([
      { commit: 'p1', clientSeed: 'seed-1' },
      { commit: 'p0', clientSeed: 'seed-0' },
      { commit: 'p2', clientSeed: 'seed-2' },
    ]);
    expect(knownSeeds(INITIAL)).toEqual([]);
  });

  test('別處啟用的一期不算：玩家種子是伺服器說的，拿它比等於沒比', () => {
    expect(knownSeeds({ ...ready(), foreign: true })).toEqual([]);
    const { s } = runWith(
      otherSeeds,
      { ...ready(), foreign: true },
      { type: 'reseed' },
      { type: 'seedActivated', active: NEXT, pending: null, revealed: REVEALED },
    );
    expect(s.revealed).toEqual({ commit: 'p1', serverSeed: REVEALED, clientSeed: '' });
    expect(knownSeeds(s).map((k) => k.commit)).toEqual([NEXT.commit, NEXT.commit]);
  });

  test('連續換兩次送不同的玩家種子；同一次的重送送同一個', () => {
    const f = seeds('s-a', 's-b');
    let { s, fx } = runWith(f, ready(), { type: 'reseed' }, { type: 'timeout' });
    expect(sent(fx)).toEqual([activate('s-a', 'p2'), activate('s-a', 'p2')]);
    ({ s, fx } = runWith(
      f,
      s,
      {
        type: 'seedActivated',
        active: { ...NEXT, clientSeed: 's-a' },
        pending: { commit: 'p3', version: V },
        revealed: REVEALED,
      },
      { type: 'reseed' },
    ));
    expect(sent(fx)).toEqual([activate('s-b', 'p3')]);
    expect(s.record?.before).toBe('p2');
  });

  test('只有待機、連線正常、有一期也有待啟用的種子時才能換；不能換時按了沒有作用', () => {
    const cases: [string, State][] = [
      ['還沒進場', INITIAL],
      ['轉動中', run(ready(), { type: 'spin' }).s],
      ['斷線', run(ready(), { type: 'down' }).s],
      ['沒有待啟用的種子', run(INITIAL, welcome({ pending: null })).s],
      ['停下來', run(ready(), { type: 'versionChanged' }).s],
      ['換種子中', runWith(otherSeeds, ready(), { type: 'reseed' }).s],
    ];
    for (const [name, s] of cases) {
      expect(canReseed(s), name).toBe(false);
      const next = run(s, { type: 'reseed' });
      expect(next.fx, name).toEqual([]);
      expect(next.s, name).toBe(s);
    }
  });

  test('待啟用種子的版本和生效版本不同：不送出、不寫紀錄，停在種子警示（§2.3 第 2.1 點）', () => {
    const s0 = run(INITIAL, welcome({ pending: { commit: 'p2', version: 'h2/1' } })).s;
    expect(s0.phase).toBe('idle');
    const { s, fx } = run(s0, { type: 'reseed' });
    expect(sent(fx)).toEqual([]);
    expect(s.halt).toBe('seed');
    expect(s.warning).toEqual({ reason: 'pendingVersion' });
    expect(s.record).toBe(s0.record);
  });

  test('伺服器啟用的玩家種子不是送出的：停在種子警示', () => {
    const { s } = runWith(
      otherSeeds,
      ready(),
      { type: 'reseed' },
      {
        type: 'seedActivated',
        active: { ...NEXT, clientSeed: 'other' },
        pending: null,
        revealed: REVEALED,
      },
    );
    expect(s.halt).toBe('seed');
    expect(s.warning).toEqual({ reason: 'clientSeed', server: { ...NEXT, clientSeed: 'other' } });
  });

  test('換種子途中斷線，重連時已經生效：記為已啟用，回待機', () => {
    const { s } = runWith(
      otherSeeds,
      ready(),
      { type: 'reseed' },
      { type: 'down' },
      welcome({ active: NEXT, pending: { commit: 'p3', version: V } }),
    );
    expect(s.phase).toBe('idle');
    expect(s.seed).toEqual(NEXT);
    expect(s.pending).toEqual({ commit: 'p3', version: V });
    expect(s.record?.state).toBe('activated');
    expect(s.foreign).toBe(false);
  });

  test('換種子途中斷線，重連時還沒生效：重送同一個玩家種子', () => {
    const { s, fx } = runWith(
      seeds('s-a', 's-b'),
      ready(),
      { type: 'reseed' },
      { type: 'down' },
      welcome({ pending: { commit: 'p2', version: V } }),
    );
    expect(s.phase).toBe('seeding');
    expect(sent(fx)).toEqual([activate('s-a', 'p2'), activate('s-a', 'p2')]);
  });

  test('紀錄頁的回應不經過局的狀態機', () => {
    const s0 = ready();
    expect(run(s0, { type: 'historyPage', entries: [] }).s).toBe(s0);
  });

  test('Welcome 記下生效版本與待啟用的種子', () => {
    const s = ready();
    expect(s.version).toBe(V);
    expect(s.versionId).toBe('rtp96');
    expect(s.pending).toEqual({ commit: 'p2', version: V });
    expect(s.revealed).toBeNull();
  });
});

describe('收集條（game-rules §12.7）', () => {
  const M = (cells: number, banked: number, lastRoundId = ''): MeterState => ({
    cells,
    banked,
    lastRoundId,
  });

  test('進場照 Welcome 的收集條畫；沒有收集條的款式是 null', () => {
    expect(run(INITIAL, welcome({ meter: M(5, 40, 'r9') })).s.meter).toEqual(M(5, 40, 'r9'));
    expect(ready().meter).toBeNull();
  });

  test('停輪之前照局前畫，停輪的那一步才換成局後：不預先亮格', () => {
    const start = run(INITIAL, welcome({ meter: M(17, 136, 'r1') }), { type: 'spin' });
    let s = start.s;
    const id = spinId(start.fx);
    const meter = { before: M(17, 136, 'r1'), after: M(0, 0, id), drops: 3, paid: 160 };
    ({ s } = run(s, {
      type: 'spinResult',
      round: round(id, { meter, totalWin: 160, balanceAfter: 5150 }),
    }));
    expect(s.phase).toBe('landing');
    expect(s.meter).toEqual(M(17, 136, 'r1'));
    ({ s } = run(s, { type: 'landed' }));
    expect(s.meter).toEqual(M(0, 0, id));
    expect(s.balance).toBe(5150);
  });

  test('有未確認的局：先照它的局後畫（Welcome 帶的就是局後），停輪後不變', () => {
    const meter = { before: M(2, 16, 'x'), after: M(3, 24, 'old'), drops: 1, paid: 0 };
    const r = round('old', { meter });
    const { s } = run(INITIAL, welcome({ unacked: r, active: SETTLED, meter: M(3, 24, 'old') }));
    expect(s.phase).toBe('landing');
    expect(s.meter).toEqual(M(3, 24, 'old'));
    expect(run(s, { type: 'landed' }).s.meter).toEqual(M(3, 24, 'old'));
  });

  test('斷線重連：照新的 Welcome 恢復（別的分頁轉過的局也算進去）', () => {
    const s = run(INITIAL, welcome({ meter: M(4, 32, 'a') })).s;
    const back = run(s, { type: 'down' }, welcome({ meter: M(6, 48, 'b') })).s;
    expect(back.meter).toEqual(M(6, 48, 'b'));
  });
});

// 用戶端當場核對收集條（game-rules §9.4、驗收 H12）。數字來自 neon-hive §10.1 第 37 局：局前 18 格、存 496，
// 花蜜 1 顆、線注 5，滿格付出 536、局後 0；路數 KING 4 連 40，總贏分 576。
describe('收集條的當場核對（game-rules §9.4）', () => {
  const HIVE = { kind: 'meter', symbol: 'NECTAR', cells: 19, value: 8 } as const;
  const M = (cells: number, banked: number, lastRoundId = ''): MeterState => ({
    cells,
    banked,
    lastRoundId,
  });
  const KING = { line: 0, symbol: 'KING', count: 4, multiplier: 8, amount: 40 };
  /** 盤面：前 drops 格是花蜜，其餘是 J。 */
  const board = (drops: number) => [
    ...Array<string>(drops).fill('NECTAR'),
    ...Array<string>(15 - drops).fill('JACK'),
  ];
  const base = (): State => ({ ...INITIAL, meterRule: HIVE });
  const start = (s = base()) =>
    run(s, welcome({ meter: M(18, 496, 'r36') }), { type: 'bet', lineBet: 5 }, { type: 'spin' });
  /** 第 37 局，照伺服器會送來的欄位；over 改掉其中幾欄。 */
  const full = (id: string, over: Partial<Round> = {}): Round =>
    round(id, {
      lineBet: 5,
      totalBet: 50,
      window: board(1),
      wins: [KING],
      totalWin: 576,
      balanceAfter: 5000 - 50 + 576,
      meter: { before: M(18, 496, 'r36'), after: M(0, 0, id), drops: 1, paid: 536 },
      ...over,
    });

  test('局內轉移照局前、花蜜數與線注重算，相符就呈現', () => {
    const w = start();
    const { s } = run(w.s, { type: 'spinResult', round: full(spinId(w.fx)) });
    expect(s).toMatchObject({ phase: 'landing', warning: null });
  });

  const meterOf = (r: Round) => {
    if (r.meter === undefined) throw new Error('沒有收集條');
    return r.meter;
  };
  const withoutMeter = (r: Round): Round => {
    const copy = { ...r };
    delete copy.meter;
    return copy;
  };
  test.each([
    [
      '花蜜數不是盤面上的花蜜格數',
      (r: Round): Round => ({ ...r, meter: { ...meterOf(r), drops: 2 } }),
    ],
    [
      '付出不是局前存量加這一局存入的',
      (r: Round): Round => ({ ...r, meter: { ...meterOf(r), paid: 500 } }),
    ],
    [
      '滿格了局後卻沒有歸零',
      (r: Round): Round => ({ ...r, meter: { ...meterOf(r), after: M(19, 536, r.roundId) } }),
    ],
    ['總贏分不是路數加付出', (r: Round): Round => ({ ...r, totalWin: 40, balanceAfter: 4990 })],
    ['收集條的款式卻沒有收集條', withoutMeter],
  ] as const)('%s：停在種子警示、不確認', (_, change) => {
    const w = start();
    const id = spinId(w.fx);
    const { s, fx } = run(w.s, { type: 'spinResult', round: change(full(id)) });
    expect(s).toMatchObject({ phase: 'halted', halt: 'seed' });
    expect(s.warning).toMatchObject({ reason: 'settled', roundId: id, why: 'meter' });
    expect(sent(fx)).toEqual([]);
  });

  test('沒有收集條的款式不核對收集條（前四款不變）', () => {
    const w = run(ready(), { type: 'spin' });
    const { s } = run(w.s, {
      type: 'spinResult',
      round: round(spinId(w.fx), { window: board(3) }),
    });
    expect(s.phase).toBe('landing');
  });

  /** 同一期接連兩局：第一局局前 0、花蜜 1 顆（線注 1）存 8；第二局沒有花蜜。 */
  function twoRounds(secondBefore: MeterState, over: Partial<Round> = {}) {
    let w = run(base(), welcome({ meter: M(0, 0) }), { type: 'spin' });
    const a = spinId(w.fx);
    const first = round(a, {
      window: board(1),
      meter: { before: M(0, 0), after: M(1, 8, a), drops: 1, paid: 0 },
    });
    w = run(w.s, { type: 'spinResult', round: first }, { type: 'landed' }, { type: 'spin' });
    const b = spinId(w.fx);
    const second = round(b, {
      nonce: 1,
      meter: {
        before: secondBefore,
        after: { ...secondBefore, lastRoundId: b },
        drops: 0,
        paid: 0,
      },
      ...over,
    });
    return { w, second };
  }

  test('同一期連續序號、上一局也在這個瀏覽器呈現：局前等於上一局的局後就呈現', () => {
    const { w, second } = twoRounds(M(1, 8, 'any'));
    expect(run(w.s, { type: 'spinResult', round: second }).s.phase).toBe('landing');
  });

  test('同一期連續序號，局前和上一局的局後不同：停在種子警示', () => {
    const { w, second } = twoRounds(M(2, 16));
    const { s } = run(w.s, { type: 'spinResult', round: second });
    expect(s).toMatchObject({ phase: 'halted', halt: 'seed' });
    expect(s.warning).toMatchObject({ reason: 'settled', why: 'meterChain' });
  });

  test('重新整理後的第一局（上一局不在這一頁呈現）：不當場判前後局，留給紀錄頁', () => {
    const { w, second } = twoRounds(M(2, 16));
    const back = { ...w.s, round: null };
    expect(run(back, { type: 'spinResult', round: second }).s.phase).toBe('landing');
  });

  test('Welcome 的收集條和這個瀏覽器上次看到的不同：只寫一句並列出兩邊，不進警示；下一次旋轉就不再寫', () => {
    const seen = { ...base(), meterSeen: M(7, 56, 'r15') };
    const { s } = run(seen, welcome({ meter: M(9, 72, 'x') }));
    expect(s.phase).toBe('idle');
    expect(s.meterNote).toEqual({ seen: M(7, 56, 'r15'), now: M(9, 72, 'x') });
    expect(run(s, { type: 'spin' }).s.meterNote).toBeNull();
  });

  test('相同、或這個瀏覽器沒看過：不寫', () => {
    expect(
      run({ ...base(), meterSeen: M(7, 56, 'r15') }, welcome({ meter: M(7, 56, 'r15') })).s
        .meterNote,
    ).toBeNull();
    expect(run(base(), welcome({ meter: M(9, 72, 'x') })).s.meterNote).toBeNull();
  });

  test('有未確認的局：Welcome 帶的是它的局後，和上次看到的比它的局前', () => {
    const meter = { before: M(7, 56, 'r15'), after: M(8, 64, 'old'), drops: 1, paid: 0 };
    const r = round('old', { window: board(1), meter });
    const seen = { ...base(), meterSeen: M(7, 56, 'r15') };
    const { s } = run(seen, welcome({ unacked: r, active: SETTLED, meter: M(8, 64, 'old') }));
    expect(s.meterNote).toBeNull();
  });
});

describe('自訂玩家種子（game-rules §2.3 第 1 點、§2.4、§16；D-2026-12-11-C-01 決定 5）', () => {
  const activate = (clientSeed: string, commit: string) => ({
    type: 'activate',
    clientSeed,
    commit,
  });
  const reseed = (clientSeed: string): Event => ({ type: 'reseed', clientSeed });

  test('格式照 §16：1–64 個英數、底線、連字號才送出，其他不送出、狀態不變', () => {
    const s0 = own();
    for (const ok of ['a', 'Z', '0', '-', '_', 'my_Seed-09', 'x'.repeat(64)]) {
      expect(customSeedProblem(s0, ok), ok).toBe('');
    }
    for (const bad of [
      '',
      ' ',
      ' a',
      'a ',
      'a b',
      'x'.repeat(65),
      '種子',
      'a.b',
      'a/b',
      'a+b',
      'é',
    ]) {
      expect(customSeedProblem(s0, bad), bad).toBe('format');
      const next = run(s0, reseed(bad));
      expect(next.fx, bad).toEqual([]);
      expect(next.s, bad).toBe(s0);
    }
  });

  test('伺服器看過的不送出：送出過的、換種子紀錄、這一期與上一期的玩家種子，別處啟用的一期也算', () => {
    const base: State = {
      ...own(),
      sent: ['used-a', 'used-b'],
      revealed: { commit: 'p0', serverSeed: 'ab'.repeat(32), clientSeed: 'seed-0' },
      record: { commit: 'p1', clientSeed: 'seed-r', version: V, before: 'p0', state: 'activated' },
    };
    const cases: [string, State, string][] = [
      ['送出過的（最早）', base, 'used-a'],
      ['送出過的（最近）', base, 'used-b'],
      ['換種子紀錄', base, 'seed-r'],
      ['這一期', base, 'seed-1'],
      ['上一期', base, 'seed-0'],
      ['別處啟用的一期', { ...ready(), foreign: true }, 'seed-1'],
    ];
    for (const [name, s0, seed] of cases) {
      expect(customSeedProblem(s0, seed), name).toBe('seen');
      const next = run(s0, reseed(seed));
      expect(next.fx, name).toEqual([]);
      expect(next.s, name).toBe(s0);
    }
    // 大小寫不同就是不同的種子（伺服器照位元組算）
    expect(customSeedProblem(base, 'USED-A')).toBe('');
  });

  test('合格的自訂種子照常換種子：送出它、紀錄記它，重送沿用同一個、不重複記', () => {
    const { s, fx } = runWith(otherSeeds, own(), reseed('my_seed-1'), { type: 'timeout' });
    expect(sent(fx)).toEqual([activate('my_seed-1', 'p2'), activate('my_seed-1', 'p2')]);
    expect(s.record?.clientSeed).toBe('my_seed-1');
    expect(s.sent).toEqual(['my_seed-1']);
    // 啟用之後，同一個再填一次就是伺服器看過的
    const done = run(s, {
      type: 'seedActivated',
      active: { commit: 'p2', clientSeed: 'my_seed-1', version: V, nextNonce: 0 },
      pending: { commit: 'p3', version: V },
      revealed: 'ab'.repeat(32),
    }).s;
    expect(done.phase).toBe('idle');
    expect(customSeedProblem(done, 'my_seed-1')).toBe('seen');
  });

  test('沒填就照舊隨機產生，產生的也記進送出過的清單', () => {
    const { s, fx } = runWith(otherSeeds, own(), { type: 'reseed' });
    expect(sent(fx)).toEqual([activate('seed-new', 'p2')]);
    expect(s.sent).toEqual(['seed-new']);
  });

  test('第一次進場送出的玩家種子也記進清單；重新整理後還在', () => {
    const { s } = run(INITIAL, welcome({ active: null, pending: PENDING }));
    expect(s.sent).toEqual(['seed-1']);
    expect(customSeedProblem(reload(s), 'seed-1')).toBe('seen');
  });

  test(`送出過的清單只留最近 ${String(SENT_LIMIT)} 個，最舊的先丟`, () => {
    const full = Array.from({ length: SENT_LIMIT }, (_, i) => `old-${String(i)}`);
    const { s } = run({ ...own(), sent: full }, reseed('newest'));
    expect(s.sent).toHaveLength(SENT_LIMIT);
    expect(s.sent[0]).toBe('old-1');
    expect(s.sent.at(-1)).toBe('newest');
    expect(customSeedProblem(s, 'old-0')).toBe('');
  });

  test('不能換種子時，合格的自訂種子也不送出', () => {
    const busy = run(own(), { type: 'spin' }).s;
    const next = run(busy, reseed('my_seed-2'));
    expect(next.fx).toEqual([]);
    expect(next.s).toBe(busy);
  });

  // 擁有者 2026-12-17：好猜的種子輸入時提醒一句、不擋（§2.4）。
  test('好猜的四條，大小寫不分、依序判斷：少於 8 個字、全是數字、同一段 1–4 個字一直重複、連續的字母', () => {
    expect(GUESSABLE_MIN).toBe(8);
    const cases: [string, SeedGuess][] = [
      ['a', 'short'],
      ['abc1234', 'short'],
      ['1234567', 'short'],
      ['12345678', 'digits'],
      ['20001231', 'digits'],
      ['0'.repeat(64), 'digits'],
      ['aaaaaaaa', 'repeat'],
      ['________', 'repeat'],
      ['abababab', 'repeat'],
      ['AbAbaBaB', 'repeat'],
      ['abcabcab', 'repeat'],
      ['ab-1ab-1ab', 'repeat'],
      ['abcdefgh', 'sequence'],
      ['ZYXWVUTS', 'sequence'],
      ['aBcDeFgHiJ', 'sequence'],
      ['my_custom-seed1', ''],
      ['abcdeabcde', ''],
      ['abcdefgi', ''],
      ['0123456a', ''],
      ['1a2b3c4d', ''],
      ['9f1c2b7e4a60d3851f7a2c9b0e6d4a13', ''],
    ];
    for (const [seed, want] of cases) expect(seedGuess(seed), seed).toBe(want);
  });

  test('好猜只提醒：格式合格、伺服器沒看過就照常送出，紀錄與清單記它', () => {
    for (const seed of ['abc1234', '12345678', 'abababab', 'abcdefgh']) {
      expect(customSeedProblem(own(), seed), seed).toBe('');
      const { s, fx } = runWith(otherSeeds, own(), reseed(seed));
      expect(sent(fx), seed).toEqual([activate(seed, 'p2')]);
      expect(s.record?.clientSeed, seed).toBe(seed);
      expect(s.sent, seed).toEqual([seed]);
    }
  });
});
