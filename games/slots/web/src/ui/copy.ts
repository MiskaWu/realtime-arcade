// 停下來的對話框與訊息列的文字（game-rules §2.3 第 5 點、§12）。純函式：畫面層只把它放進 DOM。
// 用詞照下注區：玩家看到的是「總押注」，不是線注；沒有結算的一律說「積分沒有變動」。
import type { ActiveSeed } from '../shared/domain';
import type { HaltReason, Mismatch, Settled, State, Warning, progress } from '../state/game';

export interface Dialog {
  readonly title: string;
  readonly body: string;
  /** 種子資訊：標籤與值各占一行，值可以選取複製。 */
  readonly seeds: readonly (readonly [label: string, value: string])[];
  /** 積分以伺服器為準的情況（已結算、種子期變了）列出目前餘額；其他是空字串。 */
  readonly balance: string;
  readonly button: string;
}

const fmt = (n: number): string => n.toLocaleString('en-US');

const HALT: Readonly<
  Record<Exclude<HaltReason, 'seed'>, readonly [title: string, body: string, button: string]>
> = {
  replaced: ['已在其他地方開啟', '同一時間只能在一個分頁玩。', '在這裡玩'],
  outdated: ['遊戲更新了', '重新整理就能繼續玩。', '重新整理'],
  reset: ['測試版更新了', '積分已經重設，重新整理就能繼續玩。', '重新整理'],
};

const UNCHANGED = '積分沒有變動。';
const RECHECK = '重新整理後會再核對一次。';

/** 沒有結算的警示（clientSeed 另寫，要講清楚重新整理也過不去）。 */
const WARNING: Readonly<Record<'replaced' | 'missing' | 'rejected' | 'epoch', string>> = {
  replaced: `版本沒有更新，伺服器卻換掉了下一期的種子，無法核對，所以停止下注。${UNCHANGED}${RECHECK}`,
  missing: `伺服器沒有提供可以使用的種子，所以停止下注。${UNCHANGED}重新整理後會再試一次。`,
  rejected: `伺服器以種子為由拒絕了下注。${UNCHANGED}${RECHECK}`,
  epoch: `重新連線後，伺服器用的種子和剛才不一樣，斷線期間的局無法核對。積分以伺服器為準，目前餘額列在下面。${RECHECK}`,
};

const CLIENT_SEED = `伺服器用的種子和這個瀏覽器送出的不一樣（列在下面），無法證明結果公平，所以停止下注。${UNCHANGED}重新整理會再核對一次，還是對不上就會停在這裡。`;

/** 已結算的局哪裡對不上；units 是總押注是線注的幾倍。 */
function mismatchText(f: Settled, units: number): string {
  const why: Record<Mismatch, string> = {
    lineBet: `伺服器扣的總押注 ${fmt(f.charged)} 不是你下注的總押注 ${fmt(f.sent * units)}`,
    commit: '結果用的不是目前的種子',
    totalBet: '扣的總押注和線注對不上',
    clientSeed: '結果用的玩家種子不是你的',
    nonce: '結果沒有接著上一局的順序',
  };
  return why[f.why];
}

const charged = (f: Settled): string => `扣了總押注 ${fmt(f.charged)}、贏得 ${fmt(f.won)}`;

/** 重新整理後，訊息列提示上次暫停的局。 */
export function flaggedText(f: Settled, units: number): string {
  const head =
    f.why === 'lineBet'
      ? `上一局你下注總押注 ${fmt(f.sent * units)}，伺服器`
      : `上一局的結果無法核對（${mismatchText(f, units)}），伺服器`;
  return `${head}${charged(f)}，餘額已照這個結果記帳`;
}

/** 積分用完時的訊息列；有上次暫停的局就一起說，不讓它被蓋掉。 */
export function restartText(s: State): string {
  const out = '積分用完了，可以領新的 5,000';
  return s.flagged === null ? out : `${flaggedText(s.flagged, s.betUnits)}。${out}`;
}

type Seeds = Dialog['seeds'];

/** 這一頁接受了的種子期；還沒接受就是這個瀏覽器送出的。 */
function current(s: State): Seeds {
  if (s.seed !== null) {
    return [
      ['目前的承諾', s.seed.commit],
      ['目前的玩家種子', s.seed.clientSeed],
    ];
  }
  if (s.record !== null) {
    return [
      ['送出的承諾', s.record.commit],
      ['送出的玩家種子', s.record.clientSeed],
    ];
  }
  return [];
}

/** 玩家種子不符：並列這個瀏覽器送出的與伺服器用的，不一樣的才多列。 */
function compared(s: State, srv: ActiveSeed | null): Seeds {
  const rec = s.record;
  if (rec === null) return [];
  const out: [string, string][] = [['承諾', rec.commit]];
  if (srv !== null && srv.commit !== rec.commit) out.push(['伺服器的承諾', srv.commit]);
  out.push(['這個瀏覽器送出的玩家種子', rec.clientSeed]);
  out.push(['伺服器用的玩家種子', srv?.clientSeed ?? '（伺服器沒有已啟用的種子）']);
  if (srv !== null && srv.version !== rec.version) {
    out.push(['送出的版本', rec.version], ['伺服器的版本', srv.version]);
  }
  return out;
}

const BALANCE = (s: State): string => `目前餘額 ${fmt(s.balance)}`;

function seedDialog(s: State, w: Warning): Dialog {
  const base = { title: '種子核對失敗', button: '重新整理', balance: '' };
  switch (w.reason) {
    case 'settled':
      return {
        ...base,
        title: '這一局對不上',
        body: `這一局已經結算，但${mismatchText(w, s.betUnits)}。餘額已照伺服器的結果記帳：${charged(w)}。下注先暫停；重新整理後會再核對一次，沒有問題就能繼續。`,
        seeds: w.why === 'lineBet' || w.why === 'totalBet' ? [] : current(s),
        balance: BALANCE(s),
      };
    case 'clientSeed':
      return { ...base, body: CLIENT_SEED, seeds: compared(s, w.server) };
    case 'epoch':
      return {
        ...base,
        body: WARNING.epoch,
        seeds:
          w.server === null
            ? []
            : [
                ['伺服器的承諾', w.server.commit],
                ['伺服器用的玩家種子', w.server.clientSeed],
              ],
        balance: BALANCE(s),
      };
    case 'replaced':
    case 'missing':
    case 'rejected':
      return { ...base, body: WARNING[w.reason], seeds: current(s) };
  }
}

/** 停下來時的對話框；沒有停下是 null。 */
export function stopDialog(s: State): Dialog | null {
  if (s.halt === null) return null;
  if (s.halt === 'seed') {
    // 狀態機保證種子警示一定帶原因；萬一沒有，照「伺服器沒有提供種子」說，不讓畫面壞掉。
    return seedDialog(s, s.warning ?? { reason: 'missing' });
  }
  const [title, body, button] = HALT[s.halt];
  return { title, body, button, seeds: [], balance: '' };
}

/** 免費遊戲的進度：第幾轉、共幾轉、免費遊戲累計、整局累計（state/game 的 progress）。 */
type Progress = ReturnType<typeof progress>;

/** 贏分框的三行：大數字的標籤、大數字、說明列。 */
export interface WinLines {
  label: string;
  num: string;
  why: string;
}

/** 觸發免費遊戲的那一組：符號名稱、個數、它的贏分。 */
export interface Trigger {
  readonly name: string;
  readonly count: number;
  readonly amount: number;
}

/**
 * 免費遊戲播放中的贏分框（game-rules §12.4）。spin 是畫面上那一轉，0 是觸發的展示：大字是送幾轉；
 * 之後大字一律是到目前為止的整局累計。rolling 是那一轉在轉、而且轉輪不動（減少動態），要用字說出來。
 */
export function freeLines(
  spin: number,
  p: Progress,
  mult: number,
  rolling: boolean,
  trigger: Trigger | null,
): WinLines {
  const num = fmt(p.total);
  const times = `免費遊戲贏分 ×\u00a0${String(mult)}`;
  if (spin === 0) {
    // 觸發的展示：最重要的消息（送幾轉）放大字，標籤寫是什麼觸發的與倍數。
    const label =
      trigger === null ? times : `${trigger.name} ${String(trigger.count)} 個・${times}`;
    const base = fmt(p.total);
    const why =
      trigger === null
        ? `基本局贏分 ${base}`
        : trigger.amount === p.total
          ? `${trigger.name}贏 ${base}`
          : `${trigger.name}贏 ${fmt(trigger.amount)}・基本局 ${base}`;
    return { label, num: `${String(p.of)} 轉`, why };
  }
  // 矮的橫向畫面一行只放得下「第 25／25 轉・免費遊戲 12,345」，所以倍數放在標籤列，
  // 轉動中先頂掉小計（大數字仍是整局累計）。
  const at = `第 ${String(spin)}／${String(p.of)} 轉`;
  const why = rolling ? `${at}・轉動中` : `${at}・免費遊戲 ${fmt(p.free)}`;
  return { label: `累計贏分・${times}`, num, why };
}

/** 有免費遊戲的局播完或略過之後的說明列：兩部分各贏多少，加起來是大數字。 */
export function freeSummary(p: Progress): string {
  return `基本局 ${fmt(p.total - p.free)}＋免費遊戲 ${fmt(p.free)}`;
}
