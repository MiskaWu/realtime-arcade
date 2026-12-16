// 紀錄頁與驗算面板的文字：驗算回報的每個欄位都要有玩家看得懂的名稱，用詞照 D-2026-12-11-C-01 決定 4。
import { describe, expect, test } from 'vitest';
import type { HistoryEntry, Round } from '../shared/domain';
import { NEON_GEODE } from '../shared/titles/neon-geode';
import { NEON_ORCHARD } from '../shared/titles/neon-orchard';
import { INITIAL, canReseed } from '../state/game';
import type { State } from '../state/game';
import { CHAIN_UNKNOWN } from '../state/verify';
import type { Diff, Step, StepKey } from '../state/verify';
import {
  FOREIGN,
  RESEED_HELP,
  STEP,
  UNREVEALED,
  diffText,
  fieldText,
  listHead,
  reseedBlocked,
  respinRows,
  rowStatus,
  rowText,
  rtpText,
  timeText,
  verdictText,
  versionText,
  winText,
} from './historyCopy';

const round = (over: Partial<Round> = {}): Round => ({
  roundId: 'r1',
  titleId: 'neon-orchard',
  versionId: 'rtp96',
  versionHash: 'h',
  rulesVersion: 1,
  lineBet: 1,
  totalBet: 10,
  commit: 'c',
  clientSeed: 's',
  nonce: 0,
  stops: [0, 0, 0, 0, 0],
  window: [],
  wins: [],
  totalWin: 1500,
  balanceBefore: 5000,
  balanceAfter: 6490,
  timeMs: Date.UTC(2026, 11, 11, 3, 4, 5),
  values: [],
  subs: [],
  ...over,
});
const entry = (serverSeed: string): HistoryEntry => ({ round: round(), acked: true, serverSeed });

describe('驗算的欄位名稱', () => {
  // verify.ts 回報的全部欄位（和 Go fair.Verify 相同）；新增欄位時這張表要跟著加。
  const fields: [string, string][] = [
    ['commit', '承諾'],
    ['server_seed', '伺服器種子'],
    ['rounds[r9].version_hash', '同一期另一局（r9）的版本雜湊'],
    ['rounds[r9].rules_version', '同一期另一局（r9）的規則版本'],
    ['rules_version', '規則版本'],
    ['client_seed', '玩家種子'],
    ['version_hash', '版本雜湊'],
    ['title_id', '款式'],
    ['version_id', '版本'],
    ['total_bet', '總押注'],
    ['stops[0]', '第 1 輪停點'],
    ['stops[4]', '第 5 輪停點'],
    ['window[14]', '盤面第 15 格'],
    ['wins', '中獎筆數'],
    ['wins[0].line', '第 1 筆中獎的線號'],
    ['wins[1].symbol', '第 2 筆中獎的符號'],
    ['wins[0].count', '第 1 筆中獎的連線數'],
    ['wins[0].multiplier', '第 1 筆中獎的倍數'],
    ['wins[2].amount', '第 3 筆中獎的贏分'],
    ['total_win', '總贏分'],
    ['nonce', '序號'],
    ['balance_after', '結算後的餘額'],
    ['sent.client_seed', '這個瀏覽器送出的玩家種子'],
    ['rounds[r7].client_seed', '同一期另一局（r7）的玩家種子'],
  ];
  test.each(fields)('%s → %s', (field, text) => {
    expect(fieldText(field)).toBe(text);
  });

  test('不認得的欄位原樣顯示，不吞掉', () => {
    expect(fieldText('mystery')).toBe('mystery');
  });

  test('不一致的欄位並列紀錄與重算的值', () => {
    expect(diffText({ field: 'total_win', recorded: '15', computed: '0' })).toEqual([
      '總贏分',
      '15',
      '0',
    ]);
  });
});

describe('紀錄頁的文字', () => {
  test('理論回報率寫成百分比；每個版本都找得到', () => {
    expect(rtpText('24/25')).toBe('96.00%');
    expect(rtpText('47/50')).toBe('94.00%');
    expect(rtpText('壞掉')).toBe('壞掉');
    expect(versionText(NEON_ORCHARD, 'rtp92')).toBe('rtp92（理論回報率 92.00%）');
    expect(versionText(NEON_ORCHARD, 'rtp99')).toBe('rtp99');
  });

  test('時間寫成月/日 時:分:秒（當地時間）', () => {
    expect(timeText(round().timeMs)).toMatch(/^\d{1,2}\/\d{1,2} \d{2}:\d{2}:\d{2}$/);
  });

  test('列表一列：時間、總押注、贏分；種子期公開了才可驗算', () => {
    const [, bet, win] = rowText(entry(''));
    expect([bet, win]).toEqual(['總押注 10', '贏分 1,500']);
    expect(rowStatus(NEON_ORCHARD, entry(''))).toBe('換種子後可驗算');
    expect(rowStatus(NEON_ORCHARD, entry('ab'))).toBe('可驗算');
    // 鎖定重轉的重算還沒做：第三款不管種子公開了沒都寫「還不能驗算」，不讓人點了看到「不符」。
    expect(rowStatus(NEON_GEODE, entry('ab'))).toBe('還不能驗算');
    expect(listHead(3, 50)).toContain('過去的局的重現');
  });

  // 每一項旁邊標「相符」或「不符」，名稱本身是中性的名詞，不自己說相符（百家樂驗算面板的介面審查，三款一致）。
  test('驗算各項（七項，收集條的款式另有前後局）各有名稱，名稱是中性的名詞', () => {
    expect(Object.keys(STEP)).toEqual([
      'commit',
      'draw',
      'data',
      'result',
      'nonce',
      'seed',
      'balance',
      'chain',
    ]);
    for (const n of Object.values(STEP)) expect(n).not.toMatch(/相符|相同|不符|不同/);
  });

  test('收集條的欄位寫成玩家看得懂的說法（§9.4），不留協定的欄位名', () => {
    const fields = [
      'meter',
      'meter_drops',
      'meter_paid',
      'meter_after.cells',
      'meter_after.banked',
      'meter_after.last_round_id',
      'meter_before.cells',
      'meter_before.banked',
      'meter_before.last_round_id',
    ];
    for (const f of fields) expect(fieldText(f), f).not.toMatch(/meter|_|\./);
    expect(fieldText('meter_before.banked')).toBe('局前存量');
  });

  test('對外說法：不說伺服器不能挑選結果、不說通過複核、不提自訂種子', () => {
    const all = [
      RESEED_HELP,
      FOREIGN,
      UNREVEALED,
      verdictText({ ok: true, steps: [], sentSeedKnown: true }),
      verdictText({ ok: true, steps: [], sentSeedKnown: false }),
      verdictText({ ok: false, steps: [], sentSeedKnown: true }),
      ...Object.values(STEP),
    ].join('\n');
    expect(all).not.toMatch(/不能挑|無法挑|複核|自訂|保證公平/);
  });
});

describe('換種子鍵', () => {
  const idle: State = {
    ...INITIAL,
    phase: 'idle',
    link: 'ok',
    seed: { commit: 'p1', clientSeed: 's', version: 'v', nextNonce: 0 },
    pending: { commit: 'p2', version: 'v' },
    version: 'v',
  };
  test.each<[string, State, string]>([
    ['可以換', idle, ''],
    ['換種子中', { ...idle, phase: 'seeding' }, '正在啟用種子'],
    ['斷線', { ...idle, link: 'reconnecting' }, '連線恢復後才能換種子'],
    ['連線不穩', { ...idle, link: 'unstable' }, '連線恢復後才能換種子'],
    ['已離線', { ...idle, link: 'offline' }, '連線恢復後才能換種子'],
    ['轉動中', { ...idle, phase: 'waiting' }, '這一局結束後才能換種子'],
    ['呈現中', { ...idle, phase: 'landing' }, '這一局結束後才能換種子'],
    ['不知道下一期', { ...idle, pending: null }, '正在準備種子'],
    ['還沒進場', INITIAL, '連線恢復後才能換種子'],
  ])('%s', (_, s, text) => {
    expect(reseedBlocked(s)).toBe(text);
    // 和狀態機同一個判斷：顯示可以按的時候，按下一定會送出。
    expect(reseedBlocked(s) === '').toBe(canReseed(s));
  });
});

// 總結論直接說「相符」或「不符」：「驗算失敗」聽起來像驗算程式壞了，也和每一項的相符、不符對不上。
// 不符時第一句就說差在哪：哪一項、紀錄與重算各是多少、差多少（百家樂驗算面板的介面審查，三款一致）。
describe('驗算的總結論', () => {
  const pass = (key: StepKey): Step => ({ key, ok: true, diffs: [], note: '' });
  const fail = (key: StepKey, diffs: Diff[], note = ''): Step => ({ key, ok: false, diffs, note });

  test('相符：說重算的相同', () => {
    expect(verdictText({ ok: true, steps: [pass('result')], sentSeedKnown: true })).toBe(
      '相符：停點、盤面和贏分，都和用公開的種子與款式資料重算的相同。',
    );
  });

  test('相符，但這個瀏覽器沒有這一期的紀錄：說玩家種子這局驗不到', () => {
    const t = verdictText({ ok: true, steps: [pass('seed')], sentSeedKnown: false });
    expect(t).toMatch(/^相符：/);
    expect(t).toContain('這個瀏覽器沒有這一期的紀錄，玩家種子是不是你送出的，這局驗不到');
  });

  test('相符，但收集條的上一局不在紀錄頁：總結論也說這一局之前的收集條驗不到（§9.4 第 8 步）', () => {
    const chain: Step = { key: 'chain', ok: true, diffs: [], note: CHAIN_UNKNOWN };
    const t = verdictText({ ok: true, steps: [pass('result'), chain], sentSeedKnown: true });
    expect(t).toMatch(/^相符：/);
    expect(t).toContain('這一局之前的收集條驗不到');
    expect(verdictText({ ok: true, steps: [pass('chain')], sentSeedKnown: true })).not.toContain(
      '收集條',
    );
  });

  test('不符：第一句說哪一項、紀錄與重算各是多少、差多少，其餘的列在下面', () => {
    const v = {
      ok: false,
      sentSeedKnown: true,
      steps: [
        pass('commit'),
        fail('result', [
          { field: 'total_win', recorded: '80', computed: '40' },
          { field: 'window[2]', recorded: 'ACE', computed: 'KING' },
        ]),
        fail('balance', [{ field: 'balance_after', recorded: '100', computed: '60' }]),
      ],
    };
    expect(verdictText(v)).toBe(
      '不符：總贏分不同，紀錄是 80，重算是 40（差 40）。另有 2 處不符，列在下面。',
    );
  });

  test('不符的值很長（雜湊、種子）：總結論只寫開頭，完整的值列在下面', () => {
    const v = {
      ok: false,
      sentSeedKnown: true,
      steps: [
        fail('commit', [{ field: 'commit', recorded: 'a'.repeat(64), computed: 'b'.repeat(64) }]),
      ],
    };
    expect(verdictText(v)).toBe('不符：承諾不同，紀錄是 aaaaaaaa…，重算是 bbbbbbbb…。');
  });

  test('不符但沒有不一致的欄位（無法重算）：說哪一項對不上，帶說明', () => {
    const v = {
      ok: false,
      sentSeedKnown: true,
      steps: [pass('draw'), fail('result', [], '前面的步驟不成立，無法重算')],
    };
    expect(verdictText(v)).toBe(`不符：${STEP.result}對不上（前面的步驟不成立，無法重算）。`);
  });

  test('任何情況都不說「驗算失敗」', () => {
    const all = [true, false].flatMap((ok) =>
      [true, false].map((sentSeedKnown) =>
        verdictText({
          ok,
          sentSeedKnown,
          steps: [
            ok
              ? pass('result')
              : fail('result', [{ field: 'nonce', recorded: '3', computed: '2' }]),
          ],
        }),
      ),
    );
    for (const t of all) expect(t).not.toContain('驗算失敗');
  });
});

describe('鎖定重轉的兩筆贏分（game-rules §9.2）', () => {
  const ways = { line: 0, symbol: 'JACK', count: 3, multiplier: 2, amount: 4 };
  const collect = { line: 0, symbol: 'CLUSTER', count: 15, multiplier: 375, amount: 750 };
  const bonus = { line: 0, symbol: 'CLUSTER', count: 15, multiplier: 3000, amount: 6000 };
  test('第一筆是收下幾顆，第二筆是滿盤獎；路數的贏分線號也是 0，照路數寫', () => {
    const all = [ways, collect, bonus];
    expect(all.map((w) => winText(NEON_GEODE, w, all))).toEqual([
      'J 3 連・4',
      '收下 15 顆・750',
      '滿盤獎・6,000',
    ]);
  });
  test('沒全滿只有收集一筆', () => {
    expect(winText(NEON_GEODE, { ...collect, count: 8 }, [ways, { ...collect, count: 8 }])).toBe(
      '收下 8 顆・750',
    );
  });
});

// 紀錄頁展開一局：基本局之後依序是觸發、每一轉的面額盤面（新鎖住的標出）與剩餘次數，最後是收集與總贏分（game-rules §9.2，第三款 G10）。
describe('紀錄頁的鎖定重轉明細', () => {
  const start = [1, 0, 2, 0, 3, 0, 1, 0, 0, 0, 0, 5, 0, 8, 0];
  const more = start.map((v, i) => (i === 1 ? 2 : v));
  const sub = (values: number[], index: number) => ({
    index,
    stops: [0, 0, 0, 0, 0],
    window: [],
    wins: [],
    values,
  });
  const geode = round({
    titleId: 'neon-geode',
    lineBet: 2,
    totalBet: 50,
    values: start,
    subs: [sub(more, 1), sub(more, 2), sub(more, 3), sub(more, 4)],
    wins: [{ line: 0, symbol: 'CLUSTER', count: 7, multiplier: 22, amount: 44 }],
    totalWin: 44,
  });

  test('觸發一列，之後每一轉一列；積分是面額乘線注，新鎖住的格子標出', () => {
    const rows = respinRows(NEON_GEODE, geode);
    expect(rows.map((r) => r.label)).toEqual(['觸發', '第 1 轉', '第 2 轉', '第 3 轉', '第 4 轉']);
    expect(rows[0]?.credits).toEqual(start.map((v) => v * 2));
    expect(rows[0]?.fresh).toEqual([0, 2, 4, 6, 11, 13]);
    expect(rows[1]?.fresh).toEqual([1]);
    expect(rows[2]?.fresh).toEqual([]);
  });

  test('每一列寫剩幾次、鎖住幾格與累計；出新的那一轉次數補回', () => {
    expect(respinRows(NEON_GEODE, geode).map((r) => r.note)).toEqual([
      '6 顆晶簇，鎖定重轉 3 次・累計 40',
      '新鎖住 1 格・剩 3 次・鎖住 7／15・累計 44',
      '剩 2 次・鎖住 7／15・累計 44',
      '剩 1 次・鎖住 7／15・累計 44',
      '剩 0 次・鎖住 7／15・累計 44',
    ]);
  });

  test('沒有觸發的局、沒有鎖定重轉的款式都沒有明細', () => {
    expect(respinRows(NEON_GEODE, round({ titleId: 'neon-geode' }))).toEqual([]);
    expect(respinRows(NEON_ORCHARD, geode)).toEqual([]);
  });
});
