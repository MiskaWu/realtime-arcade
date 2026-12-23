// 停下來的對話框與訊息列的文字（game-rules §2.3 第 5 點、§12）。純函式：畫面層只把它放進 DOM。
// 用詞照下注區：玩家看到的是「總押注」，不是線注；沒有結算的一律說「積分沒有變動」。
import type { ActiveSeed, LoginError, MeterState, Round } from '../shared/domain';
import type { HaltReason, Link, MeterNote, Mismatch, Settled, State, Warning } from '../state/game';
import { outcome } from '../shared/tiers';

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
  closed: ['這一款目前沒有開放', '積分沒有變動。可以回大廳玩其他款式。', '回大廳'],
  reset: ['測試版更新了', '積分已經重設，重新整理就能繼續玩。', '重新整理'],
};

const UNCHANGED = '積分沒有變動。';
const RECHECK = '重新整理後會再核對一次。';

/** 沒有結算的警示（clientSeed 另寫，要講清楚重新整理也過不去）。 */
const WARNING: Readonly<
  Record<'replaced' | 'missing' | 'rejected' | 'pendingVersion' | 'epoch', string>
> = {
  replaced: `版本沒有更新，伺服器卻換掉了下一期的種子，無法核對，所以停止下注。${UNCHANGED}${RECHECK}`,
  missing: `伺服器沒有提供可以使用的種子，所以停止下注。${UNCHANGED}重新整理後會再試一次。`,
  rejected: `伺服器以種子為由拒絕了下注。${UNCHANGED}${RECHECK}`,
  pendingVersion: `伺服器給的下一期種子，版本和現在的遊戲版本不一樣，無法核對，所以沒有換種子、停止下注。${UNCHANGED}${RECHECK}`,
  epoch: `重新連線後，伺服器用的種子和剛才不一樣，斷線期間的局無法核對。積分以伺服器為準，目前餘額列在下面。${RECHECK}`,
};

/** 第一次進場送出玩家種子後，伺服器帶回另一期；別的裝置可能真的玩過，不說「積分沒有變動」。重新整理後只標示（§2.2 第 1.1 步）。 */
const EPOCH_FIRST =
  '伺服器沒有用這個瀏覽器送出的玩家種子，另開了一期，無法證明結果公平，停止下注。積分以伺服器為準；重新整理後可繼續，但無法核對這一期。';

const CLIENT_SEED = `伺服器用的種子和這個瀏覽器送出的不一樣（列在下面），無法證明結果公平，所以停止下注。${UNCHANGED}重新整理會再核對一次，還是對不上就會停在這裡。`;

/** 已結算的局哪裡對不上；units 是總押注是線注的幾倍。 */
function mismatchText(f: Settled, units: number): string {
  const why: Record<Mismatch, string> = {
    lineBet: `伺服器扣的總押注 ${fmt(f.charged)} 不是你下注的總押注 ${fmt(f.sent * units)}`,
    commit: '結果用的不是目前的種子',
    totalBet: '扣的總押注和線注對不上',
    clientSeed: '結果用的玩家種子不是你的',
    nonce: '結果沒有接著上一局的順序',
    meter: '蜂巢存入或付出的積分和盤面對不上',
    meterChain: '蜂巢沒有接著上一局的格數與存量',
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

/**
 * 這一頁還沒有局的結果可以顯示時的訊息列。這一期不是在這個瀏覽器啟用的（別的裝置，或伺服器另開了一期），
 * 玩家種子無從核對，要讓玩家看得到（game-rules §2.3 第 3 點第 3 項）。第一版沒有種子資訊面板，標示放在這裡（§2.4）。
 */
export function startText(s: State): string {
  const lines = [
    ...(s.foreign ? ['這一期的種子不是在這個瀏覽器啟用的，無法核對玩家種子'] : []),
    ...(s.meterNote === null ? [] : [meterNoteText(s.meterNote)]),
  ];
  return lines.length === 0 ? '按旋轉開始' : lines.join('\n');
}

/** 收集條和這個瀏覽器上次看到的不同（game-rules §9.4）：一句，列出兩邊；不是警示（別的裝置的局、部署清空都會造成）。 */
function meterNoteText(n: MeterNote): string {
  const side = (m: MeterState): string => `${fmt(m.cells)} 格、存了 ${fmt(m.banked)}`;
  return `蜂巢和這個瀏覽器上次看到的不同：上次 ${side(n.seen)}，現在 ${side(n.now)}`;
}

/**
 * 積分用完時的訊息列；有上次暫停的局就一起說，不讓它被蓋掉。
 * 不寫開戶發放的數字：它是規則數值（game-rules §16），只定義在規格與結算的常數，新訪客的餘額由 Welcome 帶來（#108）。
 */
export function restartText(s: State): string {
  const out = '積分用完了，按「重新開始」領一份新的開戶積分';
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
    case 'epoch': {
      // 第一次進場的請求還沒有結果就帶回另一期（D-2026-12-09-C-05）：警示帶著這個瀏覽器送出的玩家種子，並列兩邊。
      const mine: Seeds = w.sent === null ? [] : [['這個瀏覽器送出的玩家種子', w.sent]];
      return {
        ...base,
        body: w.sent === null ? WARNING.epoch : EPOCH_FIRST,
        seeds: [
          ...mine,
          ['伺服器的承諾', w.server.commit],
          ['伺服器用的玩家種子', w.server.clientSeed],
        ],
        balance: BALANCE(s),
      };
    }
    case 'replaced':
    case 'missing':
    case 'rejected':
    case 'pendingVersion':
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

/**
 * 補看的局（斷線期間完成、不是這一頁剛送出的）在訊息列的文字：先說是補看，玩家才不會以為剛剛才贏（#85 U3）。
 * 用詞照贏分欄：贏分不超過總押注叫回收（shared/tiers.ts）。
 */
export function replayText(r: Round): string {
  const head = '斷線期間完成的局';
  if (r.totalWin === 0) return `${head}：沒有中獎`;
  return `${head}：${outcome(r.totalWin, r.totalBet) === 'win' ? '贏' : '回收'} ${fmt(r.totalWin)}`;
}

/**
 * 一局結果怎麼呈現：贏分欄的標籤、念給讀屏軟體的那一句、要不要演中獎。
 * 贏分不超過總押注（打平也是）叫回收、不演中獎，不把淨輸呈現成贏（§12.3）；補看的局只標結果、不演（#85 U3）。
 * 演到哪一級由 ui/fxPlan.ts 決定。鎖定重轉觸發的局，贏分欄的標籤由畫面層換成鎖定重轉的標籤。
 */
export function resultShow(
  r: Round,
  replay: boolean,
): { label: string; said: string; cheer: boolean } {
  const o = outcome(r.totalWin, r.totalBet);
  const plain = o === 'none' ? '沒有中獎' : `${o === 'win' ? '贏' : '回收'} ${r.totalWin}`;
  return {
    label: o === 'return' ? '回收' : '贏分',
    said: replay ? replayText(r) : plain,
    cheer: o === 'win' && !replay,
  };
}

/** 連線膠囊的文字（§12.1 條件 2 的四級）；還沒進場時的重連中說「連線中」。 */
/** 大獎以上看板還在跑分時，贏分欄寫的字（§12.3）：總贏分等看板跑完才寫，這段期間不留白，免得看起來像沒載入（#352）。 */
export const PENDING_WIN = '跑分中';

/** 送出後重送過、或伺服器忙碌而退避過，就算「確認中」（§2.1、§12.2）。 */
const CONFIRMING_TRIES = 1;

/** 確認中的說明；不是確認中回空字串。伺服器忙碌（退避過）時說明在自動重試，玩家才知道在等什麼（#192 審查）。 */
export function confirmingText(s: State): string {
  if (s.phase !== 'waiting') return '';
  if (s.backoffs > 0) return '伺服器忙碌，正在自動重試這一局，不會重複扣分';
  return s.tries >= CONFIRMING_TRIES ? '正在確認這一局的結果，不會重複扣分' : '';
}

export function linkText(s: State): string {
  const text: Record<Link, string> = {
    ok: '連線正常',
    unstable: '連線不穩',
    reconnecting: s.phase === 'loading' ? '連線中' : '重新連線中',
    offline: '已離線',
  };
  return text[s.link];
}

/** 旋轉鍵旁：連線不是正常時不能按的原因（§12.1 條件 2）。離線時旋轉鍵換成「重新連線」。 */
export const LINK_BLOCKED: Readonly<Record<Exclude<Link, 'ok'>, string>> = {
  unstable: '連線不穩，暫停下注',
  reconnecting: '重新連線中',
  offline: '已離線，按「重新連線」再試',
};

/** 訪客登入失敗時訊息列說原因；登入會自己重試，玩家不用做什麼（#85 U2）。 */
export const LOGIN_FAILED: Readonly<Record<Exclude<LoginError, ''>, string>> = {
  network: '沒有網路，連上之後會自動登入',
  limited: '登入太頻繁，稍後會自動再試',
  server: '伺服器暫時無法登入，稍後會自動再試',
};
