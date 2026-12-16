// 紀錄頁、驗算面板與換種子的文字（game-rules §9、企劃書第 6 節）。純函式：畫面層只把它放進 DOM。
// 用詞（D-2026-12-11-C-01 決定 4）：只說這一局能不能重算、重算的結果相不相符；
// 不說「伺服器不能挑選結果」或「已通過數學複核」。自訂玩家種子補做之後，說明與提示可以說「也可以自己填」（決定 4 的那一句解除）。
import { cascadeOf, cascadePlan, hits } from '../shared/cascade';
import type { Feature, HistoryEntry, Round, TitleView, Win } from '../shared/domain';
import { holdOf, holdPlan, isFeatureWin } from '../shared/respin';
import { symbolName } from '../shared/title';
import { GUESSABLE_MIN, canReseed, customSeedProblem, seedGuess } from '../state/game';
import type { Event, State } from '../state/game';
import { CHAIN_UNKNOWN, verifiable } from '../state/verify';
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

/**
 * 一筆贏分的說明：固定線寫線號；路數只寫符號與連幾輪（路數不在紀錄裡，game-rules §9.1）。
 * 鎖定重轉的兩筆（§9.2）：第一筆是收集（連線數 = 鎖住的格數），第二筆是滿盤獎；要看同一局的全部贏分才分得出來。
 */
export function winText(t: TitleView, w: Win, all: readonly Win[] = [w]): string {
  if (isFeatureWin(t, w)) {
    const extra = all.filter((x) => isFeatureWin(t, x));
    return w === extra[1] ? `滿盤獎・${fmt(w.amount)}` : `收下 ${w.count} 顆・${fmt(w.amount)}`;
  }
  const name = symbolName(t, w.symbol);
  if (t.evaluation.kind === 'lines')
    return `第 ${w.line} 線・${name} ${w.count} 連・${fmt(w.amount)}`;
  const kind = t.symbols.find((s) => s.id === w.symbol)?.kind;
  return `${name} ${w.count} ${kind === 'scatter' ? '個' : '連'}・${fmt(w.amount)}`;
}

/**
 * 局紀錄的贏分明細（game-rules §9.3）：連消的局先列基本局的每一筆，再一列掉落後的贏分（每一次在上面的連消明細），
 * 加起來是總贏分。其他局照舊每一筆「中獎 n」。
 */
export function winFacts(t: TitleView, r: Round): [string, string][] {
  const base = r.wins.map((w, i): [string, string] => [
    `中獎 ${String(i + 1)}`,
    winText(t, w, r.wins),
  ]);
  if (t.feature?.kind !== 'cascade' || r.subs.length === 0) return base;
  const later = r.subs.reduce((a, s) => a + s.wins.reduce((b, w) => b + w.amount, 0), 0);
  return [
    ...base.map(([k, v]): [string, string] => [`基本局${k}`, v]),
    ['掉落後的贏分', `${fmt(later)}（掉落 ${String(r.subs.length)} 次，每一次在上面的連消）`],
  ];
}

/** 列表的一列：時間、總押注、贏分、序號。 */
export function rowText(e: HistoryEntry): readonly [time: string, bet: string, win: string] {
  const r = e.round;
  return [timeText(r.timeMs), `總押注 ${fmt(r.totalBet)}`, `贏分 ${fmt(r.totalWin)}`];
}

/** 列表上每一局能不能驗算。 */
export function rowStatus(t: TitleView, e: HistoryEntry): string {
  if (!verifiable(t)) return '還不能驗算';
  return e.serverSeed === '' ? '換種子後可驗算' : '可驗算';
}

/** 驗算的每一項：中性的名詞，畫面在旁邊標「相符」或「不符」（三款一致）。算了什麼寫在每一項的說明裡。 */
export const STEP: Readonly<Record<StepKey, string>> = {
  commit: '伺服器種子與承諾',
  draw: '亂數',
  data: '款式資料',
  result: '停點、盤面與贏分',
  nonce: '序號',
  seed: '玩家種子',
  balance: '總押注與餘額',
  chain: '收集條的前後局',
};

/** 總結論裡的值最多寫幾個字；雜湊、種子這類長值只寫開頭，完整的列在下面。 */
const BRIEF = 16;
const brief = (s: string): string => (s.length > BRIEF ? `${s.slice(0, 8)}…` : s);
const INT = /^-?\d+$/;

/**
 * 驗算的總結論：直接說「相符」或「不符」，不說「驗算失敗」（聽起來像驗算程式壞了，也和每一項的相符、不符對不上）。
 * 不符時第一句就說差在哪：第一個不符的欄位、紀錄與重算各是多少、整數差多少；其餘的列在下面（三款一致）。
 */
export function verdictText(v: Verdict, t?: Pick<TitleView, 'feature'>): string {
  if (v.ok) {
    const what =
      t?.feature?.kind === 'cascade' ? '停點、盤面、每一次掉落和贏分' : '停點、盤面和贏分';
    const same = `相符：${what}，都和用公開的種子與款式資料重算的相同。`;
    const seed = v.sentSeedKnown
      ? ''
      : '但這個瀏覽器沒有這一期的紀錄，玩家種子是不是你送出的，這局驗不到。';
    // 收集條的上一局不在紀錄頁時，第 8 步只能說驗不到（§9.4）
    const chain = v.steps.some((s) => s.key === 'chain' && s.note === CHAIN_UNKNOWN)
      ? `${CHAIN_UNKNOWN}（上一局不在紀錄頁上）。`
      : '';
    return same + seed + chain;
  }
  const bad = v.steps.find((s) => !s.ok);
  const d = bad?.diffs[0];
  if (bad === undefined) return '不符：重算的結果和紀錄對不上。';
  if (d === undefined)
    return `不符：${STEP[bad.key]}對不上${bad.note === '' ? '' : `（${bad.note}）`}。`;
  const gap =
    INT.test(d.recorded) && INT.test(d.computed)
      ? `（差 ${fmt(Math.abs(Number(d.recorded) - Number(d.computed)))}）`
      : '';
  const more = v.steps.reduce((n, s) => n + s.diffs.length, 0) - 1;
  return (
    `不符：${fieldText(d.field, t)}不同，紀錄是 ${brief(d.recorded)}，重算是 ${brief(d.computed)}${gap}。` +
    (more > 0 ? `另有 ${fmt(more)} 處不符，列在下面。` : '')
  );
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
  meter: '收集條',
  meter_drops: '花蜜數',
  meter_paid: '蜂巢付出',
  'meter_after.cells': '局後格數',
  'meter_after.banked': '局後存量',
  'meter_after.last_round_id': '局後記的局號',
  'meter_before.cells': '局前格數',
  'meter_before.banked': '局前存量',
  'meter_before.last_round_id': '記的上一局',
};

const WIN_FIELD: Readonly<Record<string, string>> = {
  line: '線號',
  symbol: '符號',
  count: '連線數',
  multiplier: '倍數',
  amount: '贏分',
};

/** 子局的叫法（game-rules §9）：每一種追加流程一列；不知道款式時用通稱。 */
const SUB: Readonly<
  Record<Feature['kind'] | '', { readonly count: string; readonly one: string }>
> = {
  cascade: { count: '掉落次數', one: '第 # 次掉落' },
  'hold-respin': { count: '重轉次數', one: '第 # 轉' },
  // 收集條沒有子局；伺服器真的送來子局時，驗算的子局數不符要叫得出來
  meter: { count: '追加次數', one: '第 # 次追加' },
  '': { count: '追加次數', one: '第 # 次追加' },
};

/**
 * 驗算的欄位名稱（和 Go fair.Verify 的欄位名稱相同）寫成玩家看得懂的說法。
 * t 是這一局的款式：子局（subs）依它的追加流程叫「第幾次掉落」或「第幾轉」。
 */
export function fieldText(field: string, t?: Pick<TitleView, 'feature'>): string {
  const single = SINGLE[field];
  if (single !== undefined) return single;
  const sub = SUB[t?.feature?.kind ?? ''];
  if (field === 'subs') return sub.count;
  const s = /^subs\[(\d+)\]\.(.+)$/.exec(field);
  if (s !== null) {
    const rest = s[2] ?? '';
    const one = sub.one.replace('#', String(Number(s[1]) + 1));
    return `${one}的${rest === 'index' ? '次序' : fieldText(rest)}`;
  }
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
export function diffText(
  d: Diff,
  t?: Pick<TitleView, 'feature'>,
): readonly [field: string, recorded: string, computed: string] {
  return [fieldText(d.field, t), d.recorded, d.computed];
}

/** 換種子區的說明（企劃書第 6 節「換種子」）。 */
export const RESEED_HELP =
  '換種子會公開這一期的伺服器種子，這一期的每一局就能驗算；之後的局改用下一期。新的玩家種子預設由這個瀏覽器隨機產生，也可以在下面自己填。';

/**
 * 填了合格的自訂玩家種子時的提示（game-rules §6 定理 4 的例外、§2.4「§2.3 第 1 點的強制範圍」）：
 * 每期都用同一個會失去保護；送出過的清單只在這個瀏覽器。
 */
export const CUSTOM_WARN =
  '自訂的玩家種子每一期都要換一個：每期都用同一個，伺服器可以事先針對它挑選下一期的伺服器種子，結果就失去保護。這裡只擋得到這個瀏覽器送出過的種子。';

/** 好猜的自訂種子哪裡好猜（game-rules §2.4 的四條，順序同 seedGuess）。 */
const GUESS_WHY = {
  short: `少於 ${String(GUESSABLE_MIN)} 個字`,
  digits: '全是數字',
  repeat: '是同一小段一直重複',
  sequence: '是連續的字母',
} as const;

/** 好猜時提示前面多的那一句（擁有者 2026-12-17：提醒、不擋）。 */
function guessText(seed: string): string {
  const g = seedGuess(seed);
  if (g === '') return '';
  return `這個玩家種子${GUESS_WHY[g]}，很好猜：伺服器猜得到，就能事先挑一個對你不利的伺服器種子。還是可以照用。`;
}

/** 欄位下方的提示：tone 是 error 時換種子鍵停用（customSeedProblem 同一個判斷）。 */
export interface SeedHint {
  readonly tone: '' | 'error' | 'warn';
  readonly text: string;
}

/** 輸入欄填的玩家種子（呼叫端已去掉前後空白）對應的提示；沒填不說話。 */
export function customSeedHint(s: State, custom: string): SeedHint {
  if (custom === '') return { tone: '', text: '' };
  switch (customSeedProblem(s, custom)) {
    case 'format':
      return {
        tone: 'error',
        text: '只能用英文字母、數字、底線（_）和連字號（-），最多 64 個字。',
      };
    case 'seen':
      return {
        tone: 'error',
        text: '伺服器看過這個玩家種子（這個瀏覽器送出過，或是這一期、上一期的），請換一個。',
      };
    case '':
      return { tone: 'warn', text: guessText(custom) + CUSTOM_WARN };
  }
}

/** 按下換種子送出的事件：沒填就由瀏覽器隨機產生，填了就送填的。 */
export function reseedEvent(custom: string): Event {
  return custom === '' ? { type: 'reseed' } : { type: 'reseed', clientSeed: custom };
}

/** 換種子鍵不能按時的原因；可以按是空字串。custom 是輸入欄填的玩家種子（已去掉前後空白），和狀態機同一個判斷。 */
export function reseedBlocked(s: State, custom = ''): string {
  if (canReseed(s)) {
    if (custom === '') return '';
    const p = customSeedProblem(s, custom);
    if (p === 'format') return '玩家種子的格式不對';
    if (p === 'seen') return '這個玩家種子要換一個';
    return '';
  }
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

/** 有追加流程、面板還不會重算的款式，詳細頁的說明（game-rules §12.5）。 */
export const NO_REPLAY = '這一款的鎖定重轉還不能在這裡重算。上面的盤面、面額與贏分是伺服器的紀錄。';

/** 紀錄頁列表上方的說明。 */
export function listHead(count: number, limit: number): string {
  return `最近 ${fmt(Math.min(count, limit))} 局（最多 ${fmt(limit)} 局）。點一局看當時的盤面，這是過去的局的重現。`;
}

/** 紀錄頁鎖定重轉明細的一列：觸發時，或某一轉結束時（game-rules §9.2）。 */
export interface RespinRow {
  readonly label: string;
  readonly note: string;
  /** 每格的積分（面額 × 線注），空格 0。 */
  readonly credits: readonly number[];
  /** 這一列新鎖住的格子；觸發那一列是全部。 */
  readonly fresh: readonly number[];
}

/** 展開一局時，基本局之後的觸發與每一轉；沒有觸發、或這一款沒有鎖定重轉時是空的。收集與總贏分照常寫在贏分明細。 */
export function respinRows(t: TitleView, r: Round): readonly RespinRow[] {
  const f = holdOf(t);
  const plan = f === null ? null : holdPlan(r, f);
  if (f === null || plan === null) return [];
  const name = symbolName(t, f.symbol);
  return [
    {
      label: '觸發',
      note: `${String(plan.start.locked)} 顆${name}，鎖定重轉 ${String(f.respins)} 次・累計 ${fmt(plan.start.sum)}`,
      credits: plan.start.credits,
      fresh: plan.start.fresh,
    },
    ...plan.spins.map((s, i) => ({
      label: `第 ${String(i + 1)} 轉`,
      note: [
        ...(s.fresh.length > 0 ? [`新鎖住 ${String(s.fresh.length)} 格`] : []),
        `剩 ${String(s.left)} 次`,
        `鎖住 ${String(s.locked)}／${String(plan.cells)}`,
        `累計 ${fmt(s.sum)}`,
      ].join('・'),
      credits: s.credits,
      fresh: s.fresh,
    })),
  ];
}

/** 連消的一次掉落（紀錄頁的一列）。 */
export interface DropRow {
  readonly label: string;
  readonly note: string;
  /** 這一盤的盤面，照紀錄。 */
  readonly window: readonly string[];
  /** 這一盤中獎的格子（盤面索引）；沒有到上限時就是下一次會消除的格子。 */
  readonly won: readonly number[];
  /** 這一盤新補入的格子。 */
  readonly fresh: readonly number[];
}

/** 展開一局時，基本局之後的每一次掉落（第四款 G10）；沒有連消、或這一款不是連消時是空的。基本局照常畫在上面的盤面。 */
export function cascadeRows(t: TitleView, r: Round): readonly DropRow[] {
  const f = cascadeOf(t);
  const plan = f === null ? null : cascadePlan(t, r, f);
  if (plan === null) return [];
  const wild = new Set(t.symbols.filter((s) => s.kind === 'wild').map((s) => s.id));
  return plan.boards.slice(1).map((b, i) => {
    const k = i + 1;
    const one = b.wins.length === 1 && b.wins[0] !== undefined ? b.wins[0] : null;
    const what =
      one !== null
        ? `${symbolName(t, one.symbol)} ${String(one.count)} 連`
        : `${String(b.wins.length)} 組`;
    const won =
      b.wins.length === 0
        ? '沒有再中獎'
        : `${what} ${fmt(b.amount / b.multiplier)} × ${String(b.multiplier)} = ${fmt(b.amount)}`;
    const capped = plan.capped && k === plan.drops ? ['到上限，不再消除'] : [];
    return {
      label: `第 ${String(k)} 次掉落`,
      note: [`×${String(b.multiplier)}`, won, ...capped, `累計 ${fmt(b.sum)}`].join('・'),
      window: b.window,
      won: hits(t, wild, b.window, b.wins),
      fresh: b.fresh,
    };
  });
}
