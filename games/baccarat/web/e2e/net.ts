// L4 弱網路與斷線（RULES「弱網路門檻」「斷線時的行為」）共用：掛網路條件、記下伺服器那一端實際收送的訊息、讀畫面上的值。
// 「伺服器的實況」取自 netsim 和伺服器之間（netsim 的 connect）：伺服器送出的當下（還沒經過網路條件）、
// 伺服器收到的當下（已經過網路條件）。瀏覽器、伺服器與測試在同一台機器上，伺服器的 Unix 毫秒和 Date.now() 同一個時鐘。
import { Netsim } from '@arcade/netsim';
import type { Connector, ProfileName, WsMessage } from '@arcade/netsim';
import { fromBinary } from '@bufbuild/protobuf';
import { errors, expect, test } from '@playwright/test';
import type { Browser, BrowserContext, Page } from '@playwright/test';
import { Area, BetState } from '../src/gen/baccarat/v1/common_pb';
import type { BaccaratTestHook } from '../src/app/test-hook';
import { ClientMessageSchema, ServerMessageSchema } from '../src/gen/baccarat/v1/realtime_pb';
import type { ClientMessage, MyResult, ServerMessage } from '../src/gen/baccarat/v1/realtime_pb';

export type Letter = 'P' | 'B' | 'T';
export const LETTERS: readonly Letter[] = ['P', 'B', 'T'];
const LETTER: Readonly<Record<number, Letter>> = {
  [Area.PLAYER]: 'P',
  [Area.BANKER]: 'B',
  [Area.TIE]: 'T',
};

export const hex = (b: Uint8Array): string =>
  Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');

/** 二進位的框是 Node 的 Buffer（tsconfig 沒有它的型別）；文字框不是這個協定的訊息。 */
function bytesOf(m: WsMessage): Uint8Array | null {
  return typeof m === 'string' ? null : new Uint8Array(m as ArrayLike<number>);
}

export const sleepUntil = (t: number): Promise<void> =>
  new Promise((resolve) => setTimeout(resolve, Math.max(0, t - Date.now())));

export interface Heard<T> {
  /** 伺服器送出（下行）或收到（上行）的時刻，Date.now()。 */
  readonly t: number;
  readonly msg: T;
}

type Watch = (h: Heard<ServerMessage>) => boolean;

/** 等一則伺服器訊息最多多久：一局約 21 秒，等下一局開局最久也在這之內。 */
const WAIT_MS = 45_000;

/** 一位玩家在伺服器那一端的紀錄：伺服器送出了什麼、收到了什麼；斷線重連後接著記。 */
export class Wire {
  readonly down: Heard<ServerMessage>[] = [];
  readonly up: Heard<ClientMessage>[] = [];
  private watchers: Watch[] = [];

  /** 給 Netsim.attach 的 connect：照常連到伺服器，順便記下兩個方向。 */
  readonly connect: Connector = (ws) => {
    const s = ws.connectToServer();
    return {
      send: (m) => {
        const b = bytesOf(m);
        if (b !== null) this.up.push({ t: Date.now(), msg: fromBinary(ClientMessageSchema, b) });
        s.send(m);
      },
      close: (code, reason) => {
        void s.close({
          ...(code === undefined ? {} : { code }),
          ...(reason === undefined ? {} : { reason }),
        });
      },
      onMessage: (cb) => {
        s.onMessage((m) => {
          const b = bytesOf(m);
          const h = b === null ? null : { t: Date.now(), msg: fromBinary(ServerMessageSchema, b) };
          if (h !== null) this.down.push(h);
          cb(m);
          // 排進下行之後才通知：通知裡切斷連線，這一則就送不到頁面（netsim 的 cut 丟掉還沒送出的）。
          if (h !== null) this.watchers = this.watchers.filter((w) => !w(h));
        });
      },
      onClose: (cb) => {
        s.onClose(cb);
      },
    };
  };

  /**
   * 伺服器送出（或已經送出）第一則符合條件的訊息。fn 在 netsim 排進下行之後、同一個呼叫裡執行。
   * 等不到（例如一直重連，這則訊息改由快照帶過）就在 WAIT_MS 後說明在等什麼，不拖到整個測試逾時。
   */
  when(
    what: string,
    pred: (h: Heard<ServerMessage>) => boolean,
    fn?: (h: Heard<ServerMessage>) => void,
  ): Promise<Heard<ServerMessage>> {
    const seen = this.down.find(pred);
    if (seen !== undefined) {
      fn?.(seen);
      return Promise.resolve(seen);
    }
    return new Promise((resolve, reject) => {
      const watch: Watch = (h) => {
        if (!pred(h)) return false;
        clearTimeout(timer);
        fn?.(h);
        resolve(h);
        return true;
      };
      const timer = setTimeout(() => {
        this.watchers = this.watchers.filter((w) => w !== watch);
        reject(new Error(`${String(WAIT_MS / 1_000)} 秒內伺服器沒有送出${what}`));
      }, WAIT_MS);
      this.watchers.push(watch);
    });
  }

  /** 時刻 after 之後開的第一局。 */
  async opened(after: number): Promise<{ roundId: string; t: number; closesAtMs: number }> {
    const h = await this.when('開局', (x) => x.t > after && x.msg.payload.case === 'roundOpened');
    const p = h.msg.payload;
    if (p.case !== 'roundOpened') throw new Error('不是開局訊息');
    return { roundId: p.value.roundId, t: h.t, closesAtMs: Number(p.value.closesAtMs) };
  }

  /** 這一局的開牌結果（所有人都收到的那則）。 */
  async roundResult(roundId: string): Promise<{ t: number; resultUntilMs: number }> {
    const h = await this.when(
      `局 ${roundId} 的開牌結果`,
      (x) => x.msg.payload.case === 'roundResult' && x.msg.payload.value.roundId === roundId,
    );
    const p = h.msg.payload;
    if (p.case !== 'roundResult') throw new Error('不是開牌結果');
    return { t: h.t, resultUntilMs: Number(p.value.resultUntilMs) };
  }

  /** 這一局的發牌（伺服器送出的時刻與每張牌的翻牌時刻）。 */
  async dealt(roundId: string): Promise<{ t: number; reveals: number[]; untilMs: number }> {
    const h = await this.when(
      `局 ${roundId} 的發牌`,
      (x) => x.msg.payload.case === 'dealt' && x.msg.payload.value.roundId === roundId,
    );
    const p = h.msg.payload;
    if (p.case !== 'dealt') throw new Error('不是發牌');
    return {
      t: h.t,
      reveals: p.value.cards.map((c) => Number(c.revealAtMs)).sort((a, b) => a - b),
      untilMs: Number(p.value.dealUntilMs),
    };
  }

  /** 伺服器給這位玩家的這一局結果：結果訊息，或重連時快照帶的上一局結果。 */
  result(roundId: string): MyResult | undefined {
    for (const h of this.down) {
      const p = h.msg.payload;
      if (p.case === 'myResult' && p.value.roundId === roundId) return p.value;
      if (p.case === 'tableSnapshot' && p.value.lastResult?.roundId === roundId) {
        return p.value.lastResult;
      }
    }
    return undefined;
  }

  /** 伺服器在時刻 t 之前最後告訴這位玩家的積分。 */
  balanceAt(t: number): number | undefined {
    let out: number | undefined;
    for (const h of this.down) {
      if (h.t > t) break;
      const p = h.msg.payload;
      if (p.case === 'tableSnapshot' || p.case === 'betAccepted' || p.case === 'myResult') {
        out = Number(p.value.balance);
      }
    }
    return out;
  }

  /** 伺服器收到的注（bet_id 十六進位），依收到的順序；同一注收到兩次就出現兩次。 */
  betsReceived(): string[] {
    return this.up.flatMap((h) =>
      h.msg.payload.case === 'placeBet' ? [hex(h.msg.payload.value.betId)] : [],
    );
  }

  /** 伺服器對這一注的明確結果：收下（含快照裡已收下）、拒收的原因；還沒有就是 null。 */
  outcome(id: string): 'accepted' | number | null {
    for (const h of this.down) {
      const p = h.msg.payload;
      if (p.case === 'betAccepted' && p.value.bet !== undefined && hex(p.value.bet.betId) === id) {
        return 'accepted';
      }
      if (p.case === 'betRejected' && hex(p.value.betId) === id) return p.value.reason;
      if (
        p.case === 'tableSnapshot' &&
        p.value.myBets.some((b) => hex(b.betId) === id && b.state === BetState.ACCEPTED)
      ) {
        return 'accepted';
      }
    }
    return null;
  }

  /** 伺服器在時刻 t 時的階段（看它送出的最後一則階段訊息）。 */
  phaseAt(t: number): string | null {
    let out: string | null = null;
    for (const h of this.down) {
      if (h.t > t) break;
      const c = h.msg.payload.case;
      if (c === 'roundOpened') out = 'open';
      if (c === 'bettingClosed') out = 'closing';
      if (c === 'dealt') out = 'dealing';
      if (c === 'roundResult') out = 'result';
    }
    return out;
  }
}

export interface Player {
  readonly label: string;
  readonly profile: ProfileName;
  readonly ctx: BrowserContext;
  readonly page: Page;
  readonly net: Netsim;
  readonly wire: Wire;
}

/** 開一位新的訪客：自己的情境、掛上網路條件（在開頁之前），等到連線良好。 */
export async function seat(
  browser: Browser,
  baseURL: string,
  profile: ProfileName,
  label: string,
): Promise<Player> {
  const ctx = await browser.newContext({ baseURL, viewport: { width: 1280, height: 720 } });
  const wire = new Wire();
  const net = await Netsim.attach(ctx, { profile, connect: wire.connect });
  // 種子在開跑前記下：測試逾時就跑不到最後，那時才記會查不到（tools/netsim README）。
  test.info().annotations.push({
    type: 'netsim',
    description: `${label}：${profile} seed=${String(net.seed)}`,
  });
  const page = await ctx.newPage();
  await page.goto('./');
  await expect(page.locator('.stage')).toHaveAttribute('data-net', 'ok', { timeout: 30_000 });
  return { label, profile, ctx, page, net, wire };
}

/** 點一下：按鈕已經停用（截止、網路不穩）就不點，回傳 false。 */
async function press(page: Page, selector: string): Promise<boolean> {
  try {
    await page.locator(selector).click({ timeout: 1_000 });
    return true;
  } catch (e: unknown) {
    if (e instanceof errors.TimeoutError) return false;
    throw e;
  }
}

/** 押一注 100（目前選的籌碼）並確認；押注區或確認鈕已經停用（截止、網路不穩）就不押，回傳 false。 */
export async function tryBet(page: Page, area: Letter): Promise<boolean> {
  return (await press(page, `button[data-area=${area}]`)) && press(page, '[data-act=main]');
}

/** 最後一注：伺服器截止前這麼久按確認（RULES「仍可下注」：截止前不到 1 秒的注要被收下）。 */
export const LAST_BET_MS = 600;

/** 最後一注按得怎樣。 */
export interface LastBet {
  /** 有沒有在介面還收注時按到確認。 */
  readonly pressed: boolean;
  /** 按確認時離伺服器截止多少 ms。 */
  readonly toServerMs: number;
  /** 介面截止比伺服器早多少 ms（規格 table.md §6 的 lead，含頁面估計時差的誤差）。 */
  readonly leadMs: number;
}

/**
 * 介面截止前至少留這麼久按確認。判斷和按下在頁面的同一段程式裡，這段只要涵蓋頁面輪詢的間隔與主執行緒偶爾的停頓。
 */
const CONFIRM_BEFORE_UI_CUTOFF_MS = 150;

/**
 * 最後一注（L-828）：呼叫時先點押注區（呼叫端要在離截止還遠時呼叫），確認由頁面自己按，時機是
 * 「伺服器截止前 LAST_BET_MS」和「介面截止前 CONFIRM_BEFORE_UI_CUTOFF_MS」兩者較早的那一刻。
 * 介面截止比伺服器早 lead（規格 table.md §6，看往返樣本，100～1,000 ms），中等條件下 Ping 掉包重傳時會變大；
 * 固定在伺服器截止前 LAST_BET_MS 由測試程式點兩下，lead 加上點擊的時間一超過 LAST_BET_MS 就押不到。
 * 頁面的截止時刻讀自測試建置的 window.__BACCARAT_TEST__（src/app/test-hook.ts），和按確認時的判斷同一個算法。
 */
export async function lastBet(page: Page, area: Letter, closesAtMs: number): Promise<LastBet> {
  if (!(await press(page, `button[data-area=${area}]`))) {
    return { pressed: false, toServerMs: closesAtMs - Date.now(), leadMs: Number.NaN };
  }
  return page.evaluate(
    ({ closes, target, margin }) =>
      new Promise<LastBet>((resolve, reject) => {
        const hook: BaccaratTestHook | undefined = window.__BACCARAT_TEST__;
        const main = document.querySelector<HTMLButtonElement>('[data-act=main]');
        if (hook === undefined || main === null) {
          reject(new Error('頁面沒有測試鉤子或確認鈕（要用 VITE_TEST_HOOK=1 建置）'));
          return;
        }
        const sending = (): number => document.querySelectorAll('.my .sending').length;
        const step = (): void => {
          const at = Date.now();
          const left = hook.cutoffInMs();
          const toServerMs = closes - at;
          // 伺服器與瀏覽器在同一台機器上：Date.now() 就是伺服器的時鐘
          const leadMs = toServerMs - left;
          if (left <= 0) {
            resolve({ pressed: false, toServerMs, leadMs });
            return;
          }
          if (toServerMs <= target || left <= margin) {
            const before = sending();
            main.click();
            // 按下就重畫：確認有送出，這一注就會出現在「送出中」
            resolve({ pressed: sending() > before, toServerMs, leadMs });
            return;
          }
          setTimeout(step, 5);
        };
        step();
      }),
    { closes: closesAtMs, target: LAST_BET_MS, margin: CONFIRM_BEFORE_UI_CUTOFF_MS },
  );
}

/** 頁面內取樣（tools/netsim 的 startSampler）：連線狀態、階段、遮罩標題、翻開的牌數。只能用頁面裡的東西。 */
export const probe = (): Readonly<Record<string, string | number>> => {
  const st = document.querySelector<HTMLElement>('.stage');
  const over = document.querySelector<HTMLElement>('[data-h=over]');
  return {
    net: st?.dataset['net'] ?? '',
    phase: st?.dataset['phase'] ?? '',
    over:
      over !== null && !over.hidden
        ? (document.querySelector('[data-h=over-title]')?.textContent ?? '')
        : '',
    // 翻開的牌面；牌背（還沒翻）不算
    cards: document.querySelectorAll('[data-cards] .card:not(.back)').length,
  };
};

/** 畫面上跟這位玩家有關的值：積分、本局結果那句、三區自己的籤、送出中的籤數。 */
export interface Screen {
  readonly balance: string;
  readonly amount: string;
  readonly tags: Readonly<Record<Letter, readonly string[]>>;
  readonly sending: number;
}

export function readScreen(page: Page): Promise<Screen> {
  return page.evaluate(() => {
    const text = (sel: string): string => document.querySelector(sel)?.textContent ?? '';
    const tags = (a: string): string[] =>
      Array.from(document.querySelectorAll(`[data-my=${a}] span`), (e) => e.textContent);
    return {
      balance: text('[data-h=balance]'),
      amount: text('[data-h=amount]'),
      tags: { P: tags('P'), B: tags('B'), T: tags('T') },
      sending: document.querySelectorAll('.my .sending').length,
    };
  });
}

const fmt = (n: number): string => n.toLocaleString('en-US');

/**
 * 伺服器的結果在結果階段該怎麼顯示（核准的牌桌稿 docs/design/table-drafts.html：一句話的結果、各區拿回或沒中）：
 * 淨贏「你贏」、淨輸「你輸」、每注原數拿回「退回」、有贏有輸剛好打平「不輸不贏」。
 */
export function expectedScreen(r: MyResult): Screen {
  const net = r.returns.reduce((n, b) => n + b.returned - b.amount, 0);
  const staked = r.returns.reduce((n, b) => n + b.amount, 0);
  const amount =
    net > 0
      ? `你贏 ${fmt(net)}`
      : net < 0
        ? `你輸 ${fmt(-net)}`
        : r.returns.some((b) => b.returned !== b.amount)
          ? '不輸不贏'
          : `退回 ${fmt(staked)}`;
  const tags = { P: [] as string[], B: [] as string[], T: [] as string[] };
  for (const a of LETTERS) {
    const mine = r.returns.filter((b) => LETTER[b.area] === a);
    if (mine.length === 0) continue;
    const back = mine.reduce((n, b) => n + b.returned, 0);
    const stake = mine.reduce((n, b) => n + b.amount, 0);
    // 贏分不超過押注不慶祝（art-direction §6）：和局拿回本金只寫「退回」。
    tags[a] = [
      back === 0
        ? `沒中 ${fmt(stake)}`
        : back <= stake
          ? `退回 ${fmt(back)}`
          : `拿回 ${fmt(back)}（含本金）`,
    ];
  }
  return { balance: fmt(Number(r.balance)), amount, tags, sending: 0 };
}
