// 紀錄頁、驗算面板與換種子的文字（game-rules §9、企劃書第 6 節）。純函式：畫面層只把它放進 DOM。
// 用詞（D-2026-12-11-C-01 決定 4）：只說這一局能不能重算、重算的結果相不相符；
// 不說「伺服器不能挑選結果」或「已通過數學複核」，也不提自訂玩家種子（還沒有這個功能）。
import type { HistoryEntry, TitleView, Win } from '../shared/domain';
import { symbolName } from '../shared/title';
import { canReseed } from '../state/game';
import type { State } from '../state/game';
import type { Diff, StepKey, Verdict } from '../state/verify';

const fmt = (n: number): string => n.toLocaleString('en-US');
const pad = (n: number): string => String(n).padStart(2, '0');

/** 局的時間：當地時間的「月/日 時:分:秒」。 */
export function timeText(ms: number): string {
  const d = new Date(ms);
  return `${d.getMonth() + 1}/${d.getDate()} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

/** 理論回報率 "24/25" 寫成 "96.00%"；格式不對就原樣給。 */
export function rtpText(rtp: string): string {
  const [a, b] = rtp.split('/').map(Number);
  if (a === undefined || b === undefined || !Number.isFinite(a) || !Number.isFinite(b) || b === 0)
    return rtp;
  return `${((a / b) * 100).toFixed(2)}%`;
}

/** 版本與它的理論回報率；紀錄的版本 id 不在款式資料裡就只寫 id。 */
export function versionText(t: TitleView, versionId: string): string {
  const v = t.versions.find((x) => x.id === versionId);
  return v === undefined ? versionId : `${versionId}（理論回報率 ${rtpText(v.rtp)}）`;
}

/** 一筆贏分的說明：固定線寫線號；路數只寫符號與連幾輪（路數不在紀錄裡，game-rules §9.1）。 */
export function winText(t: TitleView, w: Win): string {
  const name = symbolName(t, w.symbol);
  if (t.evaluation.kind === 'lines')
    return `第 ${w.line} 線・${name} ${w.count} 連・${fmt(w.amount)}`;
  const kind = t.symbols.find((s) => s.id === w.symbol)?.kind;
  return `${name} ${w.count} ${kind === 'scatter' ? '個' : '連'}・${fmt(w.amount)}`;
}

/** 列表的一列：時間、總押注、贏分、序號。 */
export function rowText(e: HistoryEntry): readonly [time: string, bet: string, win: string] {
  const r = e.round;
  return [timeText(r.timeMs), `總押注 ${fmt(r.totalBet)}`, `贏分 ${fmt(r.totalWin)}`];
}

/** 列表上每一局能不能驗算。 */
export function rowStatus(e: HistoryEntry): string {
  return e.serverSeed === '' ? '換種子後可驗算' : '可驗算';
}

export const STEP: Readonly<Record<StepKey, string>> = {
  commit: '伺服器種子和承諾相符',
  draw: '用兩邊的種子算出亂數',
  data: '用到的款式資料找得到、沒有被改',
  result: '停點、盤面與贏分重算後相同',
  nonce: '這一期的序號從 0 起連續',
  seed: '這一期的玩家種子都相同，也是這個瀏覽器送出的',
  balance: '總押注與餘額的增減對得上贏分',
};

/** 驗算的總結。 */
export function verdictText(v: Verdict): string {
  return v.ok
    ? '驗算相符：用公開的種子與款式資料重算這一局，結果和紀錄完全相同。'
    : '驗算失敗：重算的結果和紀錄不一致，不一致的欄位列在下面。';
}

const SINGLE: Readonly<Record<string, string>> = {
  commit: '承諾',
  server_seed: '伺服器種子',
  rules_version: '規則版本',
  client_seed: '玩家種子',
  version_hash: '版本雜湊',
  title_id: '款式',
  version_id: '版本',
  total_bet: '總押注',
  total_win: '總贏分',
  balance_after: '結算後的餘額',
  'sent.client_seed': '這個瀏覽器送出的玩家種子',
  wins: '中獎筆數',
  nonce: '序號',
};

const WIN_FIELD: Readonly<Record<string, string>> = {
  line: '線號',
  symbol: '符號',
  count: '連線數',
  multiplier: '倍數',
  amount: '贏分',
};

/** 驗算的欄位名稱（和 Go fair.Verify 的欄位名稱相同）寫成玩家看得懂的說法。 */
export function fieldText(field: string): string {
  const single = SINGLE[field];
  if (single !== undefined) return single;
  let m = /^stops\[(\d+)\]$/.exec(field);
  if (m !== null) return `第 ${Number(m[1]) + 1} 輪停點`;
  m = /^window\[(\d+)\]$/.exec(field);
  if (m !== null) return `盤面第 ${Number(m[1]) + 1} 格`;
  m = /^wins\[(\d+)\]\.(\w+)$/.exec(field);
  if (m !== null) return `第 ${Number(m[1]) + 1} 筆中獎的${WIN_FIELD[m[2] ?? ''] ?? m[2] ?? ''}`;
  m = /^rounds\[(.+)\]\.(version_hash|rules_version|client_seed)$/.exec(field);
  if (m !== null) return `同一期另一局（${m[1] ?? ''}）的${SINGLE[m[2] ?? ''] ?? ''}`;
  return field;
}

/** 一個不一致的欄位：名稱、紀錄的值、重算的值。 */
export function diffText(d: Diff): readonly [field: string, recorded: string, computed: string] {
  return [fieldText(d.field), d.recorded, d.computed];
}

/** 換種子區的說明（企劃書第 6 節「換種子」）。 */
export const RESEED_HELP =
  '換種子會公開這一期的伺服器種子，這一期的每一局就能驗算；之後的局改用下一期。新的玩家種子由這個瀏覽器隨機產生。';

/** 換種子鍵不能按時的原因；可以按是空字串。 */
export function reseedBlocked(s: State): string {
  if (canReseed(s)) return '';
  if (s.phase === 'seeding') return '正在啟用種子';
  if (s.link !== 'ok') return '連線恢復後才能換種子';
  if (s.phase === 'waiting' || s.phase === 'landing') return '這一局結束後才能換種子';
  if (s.phase === 'idle') return '正在準備種子';
  return '現在不能換種子';
}

/** 這一期不是在這個瀏覽器啟用的（§2.3 第 3 點第 3 項）：出口是在這裡換一次種子（D-2026-12-09-C-05 後續）。 */
export const FOREIGN =
  '這一期的種子不是在這個瀏覽器啟用的，無法核對玩家種子。在這裡換一次種子，下一期起就能核對。';

/** 局的伺服器種子還沒公開時，詳細頁的說明。 */
export const UNREVEALED = '這一期的伺服器種子還沒公開。換種子之後，這一期的每一局都能驗算。';

/** 紀錄頁列表上方的說明。 */
export function listHead(count: number, limit: number): string {
  return `最近 ${fmt(Math.min(count, limit))} 局（最多 ${fmt(limit)} 局）。點一局看當時的盤面，這是過去的局的重現。`;
}
