// 紀錄頁與驗算面板的文字：驗算回報的每個欄位都要有玩家看得懂的名稱，用詞照 D-2026-12-11-C-01 決定 4。
import { describe, expect, test } from 'vitest';
import { cascadeOf } from '../shared/cascade';
import type { HistoryEntry, Round } from '../shared/domain';
import { NEON_GEODE } from '../shared/titles/neon-geode';
import { NEON_GLACIER } from '../shared/titles/neon-glacier';
import { NEON_ORCHARD } from '../shared/titles/neon-orchard';
import { INITIAL, canReseed, step } from '../state/game';
import type { State } from '../state/game';
import { CHAIN_UNKNOWN } from '../state/verify';
import type { Diff, Step, StepKey } from '../state/verify';
import {
  CUSTOM_WARN,
  FOREIGN,
  RESEED_HELP,
  STEP,
  UNREVEALED,
  cascadeRows,
  customSeedHint,
  diffText,
  fieldText,
  listHead,
  reseedBlocked,
  reseedEvent,
  respinRows,
  rowStatus,
  rowText,
  rtpText,
  timeText,
  verdictText,
  versionText,
  winFacts,
  winText,
} from './historyCopy';

/** 可以換種子的狀態：這一期的玩家種子是 s。 */
const seedIdle: State = {
  ...INITIAL,
  phase: 'idle',
  link: 'ok',
  seed: { commit: 'p1', clientSeed: 's', version: 'v', nextNonce: 0 },
  pending: { commit: 'p2', version: 'v' },
  version: 'v',
};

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

  // 子局的欄位依追加流程叫法：連消是「第幾次掉落」，鎖定重轉是「第幾轉」
  test.each([
    ['subs', '掉落次數'],
    ['subs[2].index', '第 3 次掉落的次序'],
    ['subs[2].stops[1]', '第 3 次掉落的第 2 輪停點'],
    ['subs[2].window[4]', '第 3 次掉落的盤面第 5 格'],
    ['subs[4].wins', '第 5 次掉落的中獎筆數'],
    ['subs[4].wins[0].amount', '第 5 次掉落的第 1 筆中獎的贏分'],
  ])('連消 %s → %s', (field, text) => {
    expect(fieldText(field, NEON_GLACIER)).toBe(text);
  });

  test('鎖定重轉的子局叫「第幾轉」；不知道款式時照樣寫得出來', () => {
    expect(fieldText('subs', NEON_GEODE)).toBe('重轉次數');
    expect(fieldText('subs[0].window[3]', NEON_GEODE)).toBe('第 1 轉的盤面第 4 格');
    expect(fieldText('subs[1].window[0]')).toBe('第 2 次追加的盤面第 1 格');
  });

  test('驗算結論與不符的欄位也用這一款的叫法', () => {
    const d = { field: 'subs[2].window[4]', recorded: 'STAR', computed: 'ACE' };
    expect(diffText(d, NEON_GLACIER)[0]).toBe('第 3 次掉落的盤面第 5 格');
    const v = {
      ok: false,
      steps: [{ key: 'result' as const, ok: false, diffs: [d], note: '' }],
      sentSeedKnown: true,
    };
    expect(verdictText(v, NEON_GLACIER)).toContain('第 3 次掉落的盤面第 5 格不同');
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

  test('對外說法：不說伺服器不能挑選結果、不說通過複核', () => {
    const all = [
      RESEED_HELP,
      CUSTOM_WARN,
      ...(['format', 'seen'] as const).map(
        (k) => customSeedHint(seedIdle, k === 'format' ? 'a b' : 's').text,
      ),
      FOREIGN,
      UNREVEALED,
      verdictText({ ok: true, steps: [], sentSeedKnown: true }),
      verdictText({ ok: true, steps: [], sentSeedKnown: false }),
      verdictText({ ok: false, steps: [], sentSeedKnown: true }),
      ...Object.values(STEP),
    ].join('\n');
    expect(all).not.toMatch(/不能挑|無法挑|複核|保證公平/);
  });

  test('自訂做好了：換種子區的說明說預設隨機產生、也可以自己填（C-01 決定 4 解除）', () => {
    expect(RESEED_HELP).toContain('隨機產生');
    expect(RESEED_HELP).toContain('也可以在下面自己填');
  });
});

describe('換種子鍵', () => {
  const idle = seedIdle;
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

  // 填了自訂的玩家種子：鍵能按的時候按下一定送出，不能按的時候按了一定不送出（同一個判斷，§2.3 第 1 點）。
  test.each<[string, State, string, string]>([
    ['沒填', idle, '', ''],
    ['合格的新種子', idle, 'fresh_seed-1', ''],
    ['格式不對', idle, 'a b', '玩家種子的格式不對'],
    ['太長', idle, 'x'.repeat(65), '玩家種子的格式不對'],
    ['這一期的玩家種子', idle, 's', '這個玩家種子要換一個'],
    ['送出過的', { ...idle, sent: ['old-1'] }, 'old-1', '這個玩家種子要換一個'],
    ['不能換的原因先說', { ...idle, phase: 'waiting' }, 'a b', '這一局結束後才能換種子'],
  ])('自訂：%s', (_, s, custom, text) => {
    expect(reseedBlocked(s, custom)).toBe(text);
    const sends = step(s, reseedEvent(custom), {
      roundId: () => 'r',
      clientSeed: () => 'random-1',
    }).effects.filter((f) => f.type === 'send');
    expect(sends.length > 0, custom).toBe(text === '');
  });

  test('欄位下方的提示：沒填不說話，格式不對與看過的是錯誤，合格的自訂種子提示每期都要換', () => {
    const s = { ...idle, sent: ['old-1'] };
    expect(customSeedHint(s, '')).toEqual({ tone: '', text: '' });
    expect(customSeedHint(s, 'a b')).toEqual({
      tone: 'error',
      text: '只能用英文字母、數字、底線（_）和連字號（-），最多 64 個字。',
    });
    expect(customSeedHint(s, 'old-1').tone).toBe('error');
    expect(customSeedHint(s, 'old-1').text).toContain('請換一個');
    expect(customSeedHint(s, 'fresh-seed-1')).toEqual({ tone: 'warn', text: CUSTOM_WARN });
    expect(CUSTOM_WARN).toContain('每一期都要換一個');
    expect(CUSTOM_WARN).toContain('只擋得到這個瀏覽器送出過的');
  });

  // 擁有者 2026-12-17：好猜的種子輸入時提醒一句、不擋（game-rules §2.4）。
  test('好猜的自訂種子多一句提醒、不擋：說出哪裡好猜，後面照樣提示每期都要換；換種子鍵照樣能按', () => {
    const s = { ...idle, sent: ['old-1'] };
    for (const [seed, why] of [
      ['abc1234', '少於 8 個字'],
      ['20001231', '全是數字'],
      ['AbAbAbAb', '是同一小段一直重複'],
      ['abcdefgh', '是連續的字母'],
    ] as const) {
      expect(customSeedHint(s, seed), seed).toEqual({
        tone: 'warn',
        text: `這個玩家種子${why}，很好猜：伺服器猜得到，就能事先挑一個對你不利的伺服器種子。還是可以照用。${CUSTOM_WARN}`,
      });
      expect(reseedBlocked(s, seed), seed).toBe('');
    }
    // 看過的照樣擋：好猜不蓋過錯誤
    expect(customSeedHint({ ...s, sent: ['12345678'] }, '12345678').tone).toBe('error');
  });

  test('沒填就送隨機的；填了就送填的', () => {
    expect(reseedEvent('')).toEqual({ type: 'reseed' });
    expect(reseedEvent('abc')).toEqual({ type: 'reseed', clientSeed: 'abc' });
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

describe('連消的明細（第四款 G10）', () => {
  /** 規格的寫法：上／中／下三列，每列第 1 到第 5 輪。 */
  const board = (s: string): string[] => {
    const rows = s.split('／').map((r) => r.trim().split(' '));
    const id = (c: string) => NEON_GLACIER.symbols.find((x) => x.code === c)?.id ?? c;
    return Array.from({ length: 15 }, (_, i) => id(rows[i % 3]?.[Math.floor(i / 3)] ?? ''));
  };
  const w = (symbol: string, count: number, multiplier: number) => ({
    line: 0,
    symbol,
    count,
    multiplier,
    amount: multiplier,
  });
  // neon-glacier §10 nonce 17：基本局冰斧 4 連 36；第 1 次掉落 K 3 連 5 × 2 = 10；第 2 次沒有再中獎
  const glacier = round({
    titleId: 'neon-glacier',
    totalBet: 25,
    window: board('Q X J W K ／ X A P F F ／ K K X I A'),
    wins: [w('AXE', 4, 36)],
    subs: [
      {
        index: 1,
        stops: [21, 2, 21, 9, 17],
        window: board('J F K J K ／ Q A J F F ／ K K P I A'),
        wins: [w('KING', 3, 10)],
        values: [],
      },
      {
        index: 2,
        stops: [20, 1, 20, 9, 17],
        window: board('K P I J K ／ J F J F F ／ Q A P I A'),
        wins: [],
        values: [],
      },
    ],
    totalWin: 46,
  });

  test('每一次掉落一列：倍數、這一次的贏分（贏分 × 倍數）與累計', () => {
    expect(cascadeRows(NEON_GLACIER, glacier).map((r) => [r.label, r.note])).toEqual([
      ['第 1 次掉落', '×2・K 3 連 5 × 2 = 10・累計 46'],
      ['第 2 次掉落', '×3・沒有再中獎・累計 46'],
    ]);
  });

  test('每一盤照紀錄畫，標出這一盤中獎的格子與新補入的格子', () => {
    const [first, second] = cascadeRows(NEON_GLACIER, glacier);
    expect(first?.window).toEqual(glacier.subs[0]?.window);
    expect(first?.won).toEqual([2, 5, 6]);
    expect(first?.fresh).toEqual([0, 3, 6, 9]);
    expect(second?.won).toEqual([]);
    expect(second?.fresh).toEqual([0, 3, 6]);
  });

  test('掉到上限那一次照樣標出中獎，並寫明不再消除', () => {
    const max = cascadeOf(NEON_GLACIER)?.maxDrops ?? 0;
    expect(max).toBe(50);
    const one = { ...glacier.subs[0], index: 1 } as Round['subs'][number];
    const many = round({
      ...glacier,
      subs: Array.from({ length: max }, (_, i) => ({
        ...one,
        index: i + 1,
      })),
    });
    const last = cascadeRows(NEON_GLACIER, many).at(-1);
    expect(last?.label).toBe(`第 ${String(max)} 次掉落`);
    expect(last?.note).toContain('到上限，不再消除');
    expect(last?.won).toEqual([2, 5, 6]);
  });

  // 2026-12-16 介面審查：明細表只列基本局的「中獎 1」，加起來對不上總贏分
  test('贏分明細：連消的局分開列基本局與掉落後，加起來是總贏分（game-rules §9.3）', () => {
    expect(winFacts(NEON_GLACIER, glacier)).toEqual([
      ['基本局中獎 1', '冰斧 4 連・36'],
      ['掉落後的贏分', '10（掉落 2 次，每一次在上面的連消）'],
    ]);
  });

  test('沒有連消的局、別的款式，贏分明細照舊是「中獎 n」', () => {
    const r = round();
    expect(winFacts(NEON_ORCHARD, r)).toEqual(
      r.wins.map((x, i) => [`中獎 ${String(i + 1)}`, winText(NEON_ORCHARD, x, r.wins)]),
    );
    expect(winFacts(NEON_GLACIER, round({ ...glacier, subs: [] }))[0]?.[0]).toBe('中獎 1');
  });

  test('沒有連消的局、別的款式都沒有明細', () => {
    expect(cascadeRows(NEON_GLACIER, round({ titleId: 'neon-glacier' }))).toEqual([]);
    expect(cascadeRows(NEON_ORCHARD, glacier)).toEqual([]);
    expect(respinRows(NEON_GLACIER, glacier)).toEqual([]);
  });
});
