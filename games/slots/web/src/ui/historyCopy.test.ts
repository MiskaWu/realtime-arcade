// 紀錄頁與驗算面板的文字：驗算回報的每個欄位都要有玩家看得懂的名稱，用詞照 D-2026-12-11-C-01 決定 4。
import { describe, expect, test } from 'vitest';
import type { HistoryEntry, Round } from '../shared/domain';
import { NEON_ORCHARD } from '../shared/titles/neon-orchard';
import { INITIAL, canReseed } from '../state/game';
import type { State } from '../state/game';
import {
  FOREIGN,
  RESEED_HELP,
  STEP,
  UNREVEALED,
  diffText,
  fieldText,
  listHead,
  reseedBlocked,
  rowStatus,
  rowText,
  rtpText,
  timeText,
  verdictText,
  versionText,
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
    expect(rowStatus(entry(''))).toBe('換種子後可驗算');
    expect(rowStatus(entry('ab'))).toBe('可驗算');
    expect(listHead(3, 50)).toContain('過去的局的重現');
  });

  test('驗算五步各有名稱；總結只說重算相不相符', () => {
    expect(Object.keys(STEP)).toEqual([
      'commit',
      'draw',
      'data',
      'result',
      'nonce',
      'seed',
      'balance',
    ]);
    expect(verdictText({ ok: true, steps: [] })).toContain('完全相同');
    expect(verdictText({ ok: false, steps: [] })).toContain('驗算失敗');
  });

  test('對外說法：不說伺服器不能挑選結果、不說通過複核、不提自訂種子', () => {
    const all = [
      RESEED_HELP,
      FOREIGN,
      UNREVEALED,
      verdictText({ ok: true, steps: [] }),
      verdictText({ ok: false, steps: [] }),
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
