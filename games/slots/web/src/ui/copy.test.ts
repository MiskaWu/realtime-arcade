import { describe, expect, test } from 'vitest';
import type { ActiveSeed, Round, SeedRecord } from '../shared/domain';
import { INITIAL, step } from '../state/game';
import type { Settled, State, Warning } from '../state/game';
import {
  LINK_BLOCKED,
  LOGIN_FAILED,
  confirmingText,
  flaggedText,
  linkText,
  replayText,
  restartText,
  resultShow,
  startText,
  stopDialog,
} from './copy';

const REC: SeedRecord = {
  commit: 'c1',
  clientSeed: 'mine',
  version: 'v1',
  before: null,
  state: 'activated',
};
const SERVER: ActiveSeed = { commit: 'c1', clientSeed: 'srv', version: 'v1', nextNonce: 4 };
const LINE_BET: Settled = {
  reason: 'settled',
  roundId: 'r1',
  why: 'lineBet',
  sent: 5,
  got: 10,
  charged: 100,
  won: 0,
};

function seedHalt(warning: Warning, over: Partial<State> = {}): State {
  return {
    ...INITIAL,
    phase: 'halted',
    halt: 'seed',
    warning,
    betUnits: 10,
    balance: 4900,
    ...over,
  };
}

function dialog(s: State) {
  const d = stopDialog(s);
  if (d === null) throw new Error('沒有對話框');
  return d;
}

describe('種子警示的對話框（game-rules §2.3 第 5 點）', () => {
  test('玩家種子不符：講實話（重新整理也會停在這裡、積分沒有變動），並列兩邊的玩家種子', () => {
    const d = dialog(seedHalt({ reason: 'clientSeed', server: SERVER }, { record: REC }));
    expect(d.title).toBe('種子核對失敗');
    expect(d.body).toContain('積分沒有變動');
    expect(d.body).toContain('還是對不上就會停在這裡');
    expect(d.body).not.toContain('這次'); // 不是按旋轉觸發的，沒有「這次」可以指
    expect(d.seeds).toEqual([
      ['承諾', 'c1'],
      ['這個瀏覽器送出的玩家種子', 'mine'],
      ['伺服器用的玩家種子', 'srv'],
    ]);
    expect(d.button).toBe('重新整理');
  });

  test('玩家種子不符、版本也不同：列出兩邊的版本；伺服器沒有種子期也照實寫', () => {
    const v = dialog(
      seedHalt(
        { reason: 'clientSeed', server: { ...SERVER, clientSeed: 'mine', version: 'v2' } },
        { record: REC },
      ),
    );
    expect(v.seeds).toContainEqual(['送出的版本', 'v1']);
    expect(v.seeds).toContainEqual(['伺服器的版本', 'v2']);
    const none = dialog(seedHalt({ reason: 'clientSeed', server: null }, { record: REC }));
    expect(none.seeds).toContainEqual(['伺服器用的玩家種子', '（伺服器沒有已啟用的種子）']);
  });

  test('已結算但線注對不上：有自己的標題，寫出總押注、實際扣的、贏分與目前餘額，不列種子', () => {
    const d = dialog(seedHalt(LINE_BET));
    expect(d.title).not.toBe('種子核對失敗');
    expect(d.body).toContain('不是你下注的總押注 50');
    expect(d.body).toContain('扣了總押注 100、贏得 0');
    expect(d.balance).toBe('目前餘額 4,900');
    expect(d.seeds).toEqual([]);
  });

  test('已結算但玩家種子對不上：列目前的承諾與玩家種子', () => {
    const d = dialog(seedHalt({ ...LINE_BET, why: 'clientSeed' }, { seed: SERVER }));
    expect(d.seeds).toEqual([
      ['目前的承諾', 'c1'],
      ['目前的玩家種子', 'srv'],
    ]);
  });

  test('種子期變了：列伺服器的承諾與玩家種子和目前餘額', () => {
    const d = dialog(
      seedHalt({ reason: 'epoch', server: { ...SERVER, commit: 'c2' }, sent: null }),
    );
    expect(d.seeds).toEqual([
      ['伺服器的承諾', 'c2'],
      ['伺服器用的玩家種子', 'srv'],
    ]);
    expect(d.balance).toBe('目前餘額 4,900');
  });

  test.each(['replaced', 'missing', 'rejected'] as const)(
    '%s：積分沒有變動，和其他沒有結算的警示同一種說法',
    (reason) => {
      expect(dialog(seedHalt({ reason })).body).toContain('積分沒有變動');
    },
  );

  test('其他停用沒有種子資訊；沒有停下就沒有對話框', () => {
    const d = dialog({ ...INITIAL, phase: 'halted', halt: 'replaced' });
    expect(d).toMatchObject({ title: '已在其他地方開啟', seeds: [], balance: '' });
    expect(stopDialog(INITIAL)).toBeNull();
  });

  // 只開預備環境的款式在正式站被拒（engine.md §3.2）：重新整理也一樣，所以不叫人重新整理，按鈕回大廳。
  test('款式沒有開放：說清楚、積分沒有變動，按鈕回大廳', () => {
    const d = dialog({ ...INITIAL, phase: 'halted', halt: 'closed' });
    expect(d).toMatchObject({ title: '這一款目前沒有開放', button: '回大廳', seeds: [] });
    expect(d.body).toContain('積分沒有變動');
    expect(d.body).not.toContain('重新整理');
  });
});

describe('上次暫停的局的提示', () => {
  test('線注對不上：用總押注寫出下注的、實際扣的與贏分，不寫局號', () => {
    expect(flaggedText(LINE_BET, 10)).toBe(
      '上一局你下注總押注 50，伺服器扣了總押注 100、贏得 0，餘額已照這個結果記帳',
    );
  });

  test('其他原因：說明無法核對，也寫出實際扣的與贏分', () => {
    expect(flaggedText({ ...LINE_BET, why: 'nonce', charged: 50, won: 20 }, 10)).toBe(
      '上一局的結果無法核對（結果沒有接著上一局的順序），伺服器扣了總押注 50、贏得 20，餘額已照這個結果記帳',
    );
  });

  test('積分用完時，提示和「可以領新的」兩句都看得到', () => {
    const out = '積分用完了，按「重新開始」領一份新的開戶積分';
    expect(restartText({ ...INITIAL, betUnits: 10 })).toBe(out);
    expect(restartText({ ...INITIAL, betUnits: 10, flagged: LINE_BET })).toBe(
      `${flaggedText(LINE_BET, 10)}。${out}`,
    );
  });

  // #108（#85 G3）：開戶發放是規則數值，只定義在 game-rules §16 與結算的常數；文案寫一份，改數值時畫面就說錯。
  test('前端原始碼不寫開戶發放的數字', () => {
    const sources = import.meta.glob(['../**/*.ts', '!../**/*.test.ts', '!../gen/**'], {
      query: '?raw',
      import: 'default',
      eager: true,
    });
    expect(Object.keys(sources).length).toBeGreaterThan(10); // 對照：真的讀到了原始碼
    for (const [path, text] of Object.entries(sources)) {
      expect(text, path).not.toMatch(/5,000|領新的 \d/);
    }
  });
});

// 資安審查（#98）：伺服器另開一期、自己挑了玩家種子時，前端照樣收下，畫面卻沒有任何標示。
describe('這一期不是在這個瀏覽器啟用的（game-rules §2.3 第 3 點第 3 項、§2.4）', () => {
  const fresh = { roundId: () => 'r1', clientSeed: () => 'seed-1' };
  const welcome = (
    active: ActiveSeed | null,
    pending: { commit: string; version: string } | null,
  ) =>
    ({
      type: 'welcome',
      balance: 5000,
      lineBets: [1, 2, 5, 10],
      betUnits: 10,
      rtp: '24/25',
      version: 'v1',
      versionId: 'rtp96',
      active,
      pending,
      unacked: null,
      meter: null,
    }) as const;
  const enter = (
    s: State,
    active: ActiveSeed | null,
    pending: { commit: string; version: string } | null,
  ) => step(s, welcome(active, pending), fresh).state;

  // D-2026-12-09-C-05：第一次進場的請求還沒有結果就帶回另一期，先停在種子警示；看過警示再重新整理才只標示。
  test('審查者的探針：送出玩家種子後斷線，重連帶回伺服器自己挑的一期，停下並並列兩邊的種子', () => {
    const sent = enter(INITIAL, null, { commit: 'p1', version: 'v1' }); // 第一次進場，送出 seed-1
    const back = { ...INITIAL, record: sent.record }; // 斷線、重新整理
    const picked = { commit: 'p2', clientSeed: 'server-picked', version: 'v1', nextNonce: 0 };
    const s = enter(back, picked, { commit: 'p3', version: 'v1' });
    expect(s).toMatchObject({ phase: 'halted', halt: 'seed' });
    const d = dialog({ ...s, balance: 4900 });
    expect(d.body).toBe(
      '伺服器沒有用這個瀏覽器送出的玩家種子，另開了一期，無法證明結果公平，停止下注。積分以伺服器為準；重新整理後可繼續，但無法核對這一期。',
    );
    expect(d.seeds).toEqual([
      ['這個瀏覽器送出的玩家種子', 'seed-1'],
      ['伺服器的承諾', 'p2'],
      ['伺服器用的玩家種子', 'server-picked'],
    ]);
    expect(d.balance).toBe('目前餘額 4,900');
    // 看過警示再重新整理：可以繼續，訊息列寫出無法核對。
    const after = enter({ ...INITIAL, record: s.record }, picked, { commit: 'p3', version: 'v1' });
    expect(after).toMatchObject({ phase: 'idle', foreign: true });
    expect(startText(after)).toBe('這一期的種子不是在這個瀏覽器啟用的，無法核對玩家種子');
  });

  test('這個瀏覽器沒有紀錄（別的裝置啟用的）也標示；是這個瀏覽器啟用的照常寫「按旋轉開始」', () => {
    const other = enter(INITIAL, { ...SERVER, nextNonce: 0 }, null);
    expect(startText(other)).toBe('這一期的種子不是在這個瀏覽器啟用的，無法核對玩家種子');
    const mine = step(
      enter(INITIAL, null, { commit: 'p1', version: 'v1' }),
      {
        type: 'seedActivated',
        pending: null,
        revealed: '',
        active: { commit: 'p1', clientSeed: 'seed-1', version: 'v1', nextNonce: 0 },
      },
      fresh,
    ).state;
    expect(mine).toMatchObject({ phase: 'idle', foreign: false });
    expect(startText(mine)).toBe('按旋轉開始');
  });

  // #107 審查：畫面照警示本身說話。第 1.1 步重送時這一頁會暫時記住伺服器說的那一期，用「這一頁有沒有種子期」
  // 判斷是不是第一次進場，對話框會退回舊說法。
  test('警示帶著送出的玩家種子時，這一頁有種子期也用第一次進場的說法；沒帶時用舊說法', () => {
    const server = { ...SERVER, commit: 'c2' };
    const first = dialog(seedHalt({ reason: 'epoch', server, sent: 'mine' }, { seed: SERVER }));
    expect(first.body).toContain('伺服器沒有用這個瀏覽器送出的玩家種子');
    expect(first.seeds[0]).toEqual(['這個瀏覽器送出的玩家種子', 'mine']);
    const same = dialog(seedHalt({ reason: 'epoch', server, sent: null }, { record: REC }));
    expect(same.body).toContain('重新連線後');
    expect(same.seeds.map(([k]) => k)).toEqual(['伺服器的承諾', '伺服器用的玩家種子']);
  });
});

describe('補看的局（舊版 §2.1 補看、§2.2 第 2.3 步；#85 U3）', () => {
  const r = (totalWin: number): Round => ({
    roundId: 'r1',
    titleId: 'neon-orchard',
    versionId: 'rtp96',
    versionHash: 'h',
    rulesVersion: 1,
    lineBet: 5,
    totalBet: 50,
    commit: 'c1',
    clientSeed: 'mine',
    nonce: 3,
    stops: [0, 0, 0, 0, 0],
    window: [],
    wins: [],
    totalWin,
    balanceBefore: 1000,
    balanceAfter: 1000 - 50 + totalWin,
    timeMs: 0,
    values: [],
    subs: [],
  });

  test.each([
    [0, '斷線期間完成的局：沒有中獎'],
    [20, '斷線期間完成的局：回收 20'],
    [50, '斷線期間完成的局：回收 50'],
    [51, '斷線期間完成的局：贏 51'],
    [1250, '斷線期間完成的局：贏 1,250'],
  ])('贏分 %i：%s', (win, text) => {
    expect(replayText(r(win))).toBe(text);
  });
});

// 規章「0 < 贏分 ≤ 總押注時呈現為『回收』，不用中獎演出」：不把淨輸或打平呈現成贏（§12.3；驗收 c-slots-fx F1）。
// 演到哪一級由 shared/tiers.ts 與 ui/fxPlan.ts 決定，這裡只管文字與要不要演。
describe('結果呈現：贏分欄、念出的那一句、要不要演中獎', () => {
  const r = (totalWin: number): Round => ({
    roundId: 'r1',
    titleId: 'neon-orchard',
    versionId: 'rtp96',
    versionHash: 'h',
    rulesVersion: 1,
    lineBet: 5,
    totalBet: 50,
    commit: 'c1',
    clientSeed: 'mine',
    nonce: 3,
    stops: [0, 0, 0, 0, 0],
    window: [],
    wins:
      totalWin > 0
        ? [{ line: 1, symbol: 'CHERRY', count: 3, multiplier: totalWin / 5, amount: totalWin }]
        : [],
    totalWin,
    balanceBefore: 1000,
    balanceAfter: 1000 - 50 + totalWin,
    timeMs: 0,
    values: [],
    subs: [],
  });

  test.each([
    // 贏分、補看、贏分欄、念出的那一句、演中獎（總押注 50）
    [0, false, '贏分', '沒有中獎', false],
    [5, false, '回收', '回收 5', false],
    [49, false, '回收', '回收 49', false],
    [50, false, '回收', '回收 50', false],
    [51, false, '贏分', '贏 51', true],
    [500, false, '贏分', '贏 500', true],
    [0, true, '贏分', '斷線期間完成的局：沒有中獎', false],
    [20, true, '回收', '斷線期間完成的局：回收 20', false],
    [50, true, '回收', '斷線期間完成的局：回收 50', false],
    [500, true, '贏分', '斷線期間完成的局：贏 500', false],
  ])('贏分 %i、補看 %s：%s／%s，演中獎 %s', (win, replay, label, said, cheer) => {
    expect(resultShow(r(win), replay)).toEqual({ label, said, cheer });
  });
});

describe('連線狀態與登入失敗的文字（game-rules §12.1 條件 2；#85 U2）', () => {
  test.each([
    ['ok', 'idle', '連線正常'],
    ['unstable', 'idle', '連線不穩'],
    ['reconnecting', 'loading', '連線中'],
    ['reconnecting', 'idle', '重新連線中'],
    ['offline', 'idle', '已離線'],
  ] as const)('膠囊：%s／%s 是「%s」', (link, phase, text) => {
    expect(linkText({ ...INITIAL, link, phase })).toBe(text);
  });

  test('旋轉鍵旁：三種不能按的連線狀態各有一句；離線要說怎麼辦', () => {
    expect(LINK_BLOCKED).toEqual({
      unstable: '連線不穩，暫停下注',
      reconnecting: '重新連線中',
      offline: '已離線，按「重新連線」再試',
    });
  });

  test('登入失敗說原因，不停在「連線中」', () => {
    expect(Object.keys(LOGIN_FAILED).sort()).toEqual(['limited', 'network', 'server']);
    for (const t of Object.values(LOGIN_FAILED)) expect(t).toMatch(/自動/);
  });
});

// game-rules §12.2；#192 審查：伺服器一直忙碌時，玩家不該只看到「正在確認」而不知道在等什麼。
describe('確認中的說明', () => {
  const waiting = (over: Partial<State>): State => ({ ...INITIAL, phase: 'waiting', ...over });
  test('剛送出、沒重送也沒退避：還不是確認中', () => {
    expect(confirmingText(waiting({}))).toBe('');
  });
  test('沒有回應而重送過：正在確認', () => {
    expect(confirmingText(waiting({ tries: 1 }))).toBe('正在確認這一局的結果，不會重複扣分');
  });
  test('伺服器忙碌而退避過（含同時重送過）：說明自動重試', () => {
    const busy = '伺服器忙碌，正在自動重試這一局，不會重複扣分';
    expect(confirmingText(waiting({ backoffs: 1 }))).toBe(busy);
    expect(confirmingText(waiting({ backoffs: 2, tries: 1 }))).toBe(busy);
  });
  test('不是等待結果：沒有確認中的說明', () => {
    expect(confirmingText({ ...INITIAL, phase: 'idle', tries: 3, backoffs: 1 })).toBe('');
  });
});

describe('換種子時待啟用種子的版本不對（game-rules §2.3 第 2.1 點）', () => {
  test('說沒有換成、積分沒有變動，列出目前的承諾與玩家種子', () => {
    const d = dialog(seedHalt({ reason: 'pendingVersion' }, { seed: SERVER }));
    expect(d.title).toBe('種子核對失敗');
    expect(d.body).toContain('沒有換種子');
    expect(d.body).toContain('積分沒有變動');
    expect(d.seeds).toEqual([
      ['目前的承諾', 'c1'],
      ['目前的玩家種子', 'srv'],
    ]);
    expect(d.balance).toBe('');
  });
});

// Welcome 的收集條和這個瀏覽器上次看到的不同（game-rules §9.4、驗收 H12）：只寫一句、列出兩邊，不是警示。
test('收集條和上次看到的不同：開始提示寫一句並列出兩邊的格數與存量', () => {
  const M = (cells: number, banked: number) => ({ cells, banked, lastRoundId: '' });
  const s: State = { ...INITIAL, meterNote: { seen: M(7, 56), now: M(9, 1072) } };
  expect(startText(s)).toBe(
    '蜂巢和這個瀏覽器上次看到的不同：上次 7 格、存了 56，現在 9 格、存了 1,072',
  );
  expect(startText({ ...s, foreign: true })).toBe(
    '這一期的種子不是在這個瀏覽器啟用的，無法核對玩家種子\n蜂巢和這個瀏覽器上次看到的不同：上次 7 格、存了 56，現在 9 格、存了 1,072',
  );
});
