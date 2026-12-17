// L4 共用：開頁、配對、等階段、讀測試鉤子（netcode §12）。
import { expect, test } from '@playwright/test';
import type { APIRequestContext, Page } from '@playwright/test';
import type { FxStats } from '../src/app/test-hook';

export const Phase = { Waiting: 1, Countdown: 2, Playing: 3, Boss: 4, Settling: 5 } as const;
export { ROUND_TICKS } from '../src/shared/rules';

/** 開首頁、等 PixiJS 與測試鉤子就緒。首頁對 baseURL 解析（相對參照），prefix 專案才會開在前綴底下。 */
export async function openGame(page: Page, query = ''): Promise<void> {
  await page.goto(`./${query}`);
  await page.waitForSelector('body[data-ready="1"]');
  await page.waitForFunction(() => window.__MR_TEST__ !== undefined);
}

/** 開首頁、在大廳填好名稱，停在按「開始配對」之前。 */
async function readyInLobby(page: Page, name: string): Promise<void> {
  await openGame(page);
  await page.getByTestId('name').fill(name);
  await expect(page.getByTestId('start')).toBeEnabled();
}

/** 等到拿到房間與座位，回傳房間 id。 */
async function waitRoom(page: Page): Promise<string> {
  const handle = await page.waitForFunction(
    () => {
      const id = window.__MR_TEST__?.roomId() ?? '';
      return id === '' ? null : id;
    },
    undefined,
    { timeout: 20_000 },
  );
  const id = await handle.jsonValue();
  await handle.dispose();
  return id ?? '';
}

/** 單頁：在大廳輸入名稱、按開始配對，等到拿到房間與座位。多頁同房用 joinTogether。 */
export async function joinGame(page: Page, name: string): Promise<void> {
  await readyInLobby(page, name);
  await page.getByTestId('start').click();
  await waitRoom(page);
}

/**
 * 多頁同房（lessons L-040）：每頁都載入完、填好名稱之後，才一起按開始。
 * 伺服器從第一個人加入配對起只等 3 秒湊人（playwright.config.ts 的 MR_MATCH_WAIT_MS），頁面載入的快慢不能算進這個窗：
 * 各頁各自「載入 → 填名 → 按開始」的話，CI 上載入最慢的那頁會晚到、被分進新房。
 * 回傳共同的房間 id；沒有全部分進同一房就失敗，訊息附各頁的房間與按下開始的時間。
 */
export async function joinTogether(
  pages: readonly Page[],
  names: readonly string[],
): Promise<string> {
  if (names.length !== pages.length) throw new Error('joinTogether：頁數與名稱數不同');
  await Promise.all(pages.map((p, i) => readyInLobby(p, names[i] ?? '')));
  const t0 = Date.now();
  const pressedMs = await Promise.all(
    pages.map(async (p) => {
      await p.getByTestId('start').click();
      return Date.now() - t0;
    }),
  );
  const rooms = await Promise.all(pages.map((p) => waitRoom(p)));
  expect(
    new Set(rooms).size,
    `房間：${rooms.join(', ')}；各頁按下開始的時間（ms）：${pressedMs.join(', ')}`,
  ).toBe(1);
  return rooms[0] ?? '';
}

/** 鉤子 predictions() 的一筆（netcode §12）。 */
export interface PredictionView {
  clientSeq: number;
  bet: number;
  status: string;
  bulletId: number;
  reason: number;
  /** 建立這一發時頁面的本地時間（毫秒）。 */
  pressedAt: number;
}

/** 同一個 JS 工作內讀出的鉤子狀態：欄位之間可以互相比較。籌碼欄位都是自己座位的。 */
export interface Sample {
  tick: number;
  desync: number;
  /** 權威籌碼（鏡像的 seats[seat].chips）。 */
  chips: number;
  /** 累計派彩。命中派彩隨時會讓 chips 往上跳；chips − paidOut 只隨開火與到期退還變動。 */
  paidOut: number;
  /** 能花的籌碼 = 權威籌碼 − 未確認押注（netcode §6），本地預檢用；HUD 顯示的是畫面時刻的值，見 Mirror.chipsAt。 */
  spendableChips: number;
  predictions: PredictionView[];
}

/** 在取樣之間送出的一發；unchecked 走 fireUnchecked（跳過本地預檢）。 */
export interface Shot {
  angle: number;
  bet: number;
  unchecked?: boolean;
}

/**
 * 在同一個 JS 工作內：取樣、依序開火、再取樣（lessons L-040）。
 * 兩次 page.evaluate 之間瀏覽器會處理新到的 Frame，命中派彩與到期退還隨時會改籌碼；
 * 要互相比較的值一律取自同一次呼叫，不拿兩次 evaluate 讀到的值比較。shots 為空就是單純取樣。
 */
export async function sampleAround(
  page: Page,
  shots: readonly Shot[] = [],
): Promise<{ before: Sample; seqs: number[]; after: Sample }> {
  return page.evaluate((list) => {
    const h = window.__MR_TEST__;
    if (h === undefined) throw new Error('沒有測試鉤子');
    // 欄位改名或拿掉時會讀到 undefined，相減得 NaN；toBe 用 Object.is，NaN 等於 NaN，
    // 斷言會默默通過。所以每個數字都先確認是有限的數。
    const num = (v: unknown, name: string): number => {
      if (typeof v !== 'number' || !Number.isFinite(v)) {
        throw new Error(`${name} 不是有限的數字：${String(v)}`);
      }
      return v;
    };
    const read = (): Sample => {
      const seat = h.seat();
      const state = h.publicState() as { seats?: { chips?: unknown; paidOut?: unknown }[] };
      const me = state.seats?.[seat];
      if (me === undefined) throw new Error(`publicState 沒有座位 ${String(seat)}`);
      return {
        tick: num(h.tick(), 'tick'),
        desync: num(h.desyncCount(), 'desyncCount'),
        chips: num(me.chips, 'chips'),
        paidOut: num(me.paidOut, 'paidOut'),
        spendableChips: num(h.spendableChips(), 'spendableChips'),
        predictions: h.predictions(),
      };
    };
    const before = read();
    const seqs = list.map((s) =>
      s.unchecked === true ? h.fireUnchecked(s.angle, s.bet) : h.fire(s.angle, s.bet),
    );
    return { before, seqs, after: read() };
  }, shots);
}

/** 同一瞬間讀出可以互相比較的值（見 sampleAround）。 */
export async function sample(page: Page): Promise<Sample> {
  return (await sampleAround(page)).after;
}

/**
 * 演出的一步（runFx）。at 是從開始播算起的毫秒，不寫就是一開始；一步只寫一種動作：
 * play 播 demoFx（演出、目標種類、座位，預設自己）、press 按一下開火（空白鍵）、resume 分頁回到前景。
 */
export interface FxStep {
  at?: number;
  play?: readonly [what: string, kind: number, seat?: number];
  press?: true;
  resume?: true;
}

/** start 是一開始那幾步播完的那一刻；before 是每個延後的步驟動手前的那一刻；frames 是之後每一幀。 */
export interface FxRun {
  start: FxStats;
  before: FxStats[];
  frames: FxStats[];
}

/**
 * 播演出並讀它的狀態，全部在頁面裡的一次呼叫做完（lessons L-040）。
 * 演出照畫面時間走：播和讀分成兩次 page.evaluate 的話，CI 畫得慢時，讀到之前金幣已經落袋、震動已經停了。
 * 播完 at = 0 的步驟後在同一個 JS 工作裡讀 start；之後每一幀讀一次，直到畫面至少走到最後一步的 watchMs 毫秒後。
 * 數量比 start，「一直沒有」「有暗下來」這類看 frames。
 */
export async function runFx(page: Page, steps: readonly FxStep[], watchMs: number): Promise<FxRun> {
  return page.evaluate(
    async ([list, watch]) => {
      const h = window.__MR_TEST__;
      if (h === undefined) throw new Error('沒有測試鉤子');
      const frame = (): Promise<void> =>
        new Promise((done) => {
          requestAnimationFrame(() => {
            done();
          });
        });
      const act = (s: FxStep): void => {
        if (s.play !== undefined) h.demoFx(s.play[0], s.play[1], s.play[2] ?? 0);
        if (s.press === true) {
          for (const type of ['keydown', 'keyup']) {
            window.dispatchEvent(new KeyboardEvent(type, { code: 'Space', bubbles: true }));
          }
        }
        // 分頁回到前景時瀏覽器會送 visibilitychange（document.hidden 是 false），走的是遊戲裡真正的那條路
        if (s.resume === true) document.dispatchEvent(new Event('visibilitychange'));
      };
      // 剛載入時還沒畫過任何一幀，演出會從過時的時鐘起算；等畫面真的在走再播
      await frame();
      await frame();
      const later = list.filter((s) => (s.at ?? 0) > 0).sort((a, b) => (a.at ?? 0) - (b.at ?? 0));
      const t0 = performance.now();
      for (const s of list) if ((s.at ?? 0) === 0) act(s);
      const run: FxRun = { start: h.fxStats(), before: [], frames: [] };
      let lastStep = 0;
      // 讀到的狀態是畫面上一次更新的，畫得慢時比牆上時鐘落後一到兩幀。上一次讀之後畫面一定又更新過，
      // 所以上一次讀的時刻就是它的下界：照下界算看夠了沒，不會在畫面還沒走到時就收工
      let drawn = 0;
      for (;;) {
        await frame();
        const ms = performance.now() - t0;
        for (let s = later[0]; s !== undefined && (s.at ?? 0) <= ms; s = later[0]) {
          run.before.push(h.fxStats());
          act(s);
          later.shift();
          lastStep = ms;
        }
        run.frames.push(h.fxStats());
        if (later.length === 0 && drawn - lastStep >= watch) return run;
        drawn = ms;
      }
    },
    [steps, watchMs] as const,
  );
}

/**
 * 至少等 ms 毫秒再做下一個動作（lessons L-902）。spec 裡不得直接呼叫 waitForTimeout（eslint.config.js），
 * 固定等待只能經這裡或 quietFor，寫出這段等待的用意。
 * 機器慢只會讓它等得更久，所以只用在「下一個動作需要這段時間先過去」：本地冷卻過了才開下一發、按著不放讓防誤觸計時。
 * 不能拿來等頁面做完什麼再斷言結果：那要用 waitForFunction／expect.poll 等那件事本身。
 */
export async function atLeast(page: Page, ms: number): Promise<void> {
  await page.waitForTimeout(ms);
}

/**
 * 「之後什麼都沒發生」的斷言（lessons L-902）：先等頁面自己回報收尾完了（settled 在頁面裡成立），
 * 再讀 read、看 ms 毫秒內不變，回傳那個值。沒有先等收尾就開始計時的話，CI 機器忙時頁面晚了幾百毫秒才開的
 * 那一發（例如冷卻中按的那一下補開）會被算成「放開之後又多開了」。
 */
export async function quietFor<T>(
  page: Page,
  settled: () => boolean,
  read: () => Promise<T>,
  ms: number,
  message: string,
): Promise<T> {
  await page.waitForFunction(settled, undefined, { timeout: 10_000 }).catch((e: unknown) => {
    throw new Error(`${message}：等不到收尾（${String(e)}）`);
  });
  const v = await read();
  await page.waitForTimeout(ms);
  const after: unknown = await read();
  expect(after, message).toEqual(v);
  return v;
}

/** 扳機靜下來了：沒有按著，也沒有記住要補開的那一發（quietFor 的 settled）。 */
export const triggerIdle = (): boolean => window.__MR_TEST__?.triggerIdle() ?? false;

export async function waitPhase(page: Page, phase: number, timeout = 20_000): Promise<void> {
  await page.waitForFunction((p) => (window.__MR_TEST__?.phase() ?? 0) >= p, phase, { timeout });
}

export async function waitResult(page: Page, timeout = 130_000): Promise<void> {
  await page.waitForFunction(() => window.__MR_TEST__?.result() !== null, undefined, { timeout });
}

/** 合法角度範圍的中間值加上偏移（夾在範圍內）。 */
export async function aimAt(page: Page, offset: number): Promise<number> {
  const [lo, hi] = await page.evaluate(() => window.__MR_TEST__?.aimRange() ?? [0, 0]);
  return Math.max(lo, Math.min(hi, Math.round((lo + hi) / 2 + offset)));
}

/** 在頁面內每 intervalMs 以隨機角度開一槍（走與 UI 相同的路徑），直到結算。 */
export async function autoFire(page: Page, intervalMs: number, bet: number): Promise<void> {
  await page.evaluate(
    ([ms, b]) => {
      const hook = window.__MR_TEST__;
      if (hook === undefined) return;
      const [lo, hi] = hook.aimRange();
      const id = window.setInterval(() => {
        if (hook.result() !== null) {
          window.clearInterval(id);
          return;
        }
        hook.fire(Math.round(lo + Math.random() * (hi - lo)), b);
      }, ms);
    },
    [intervalMs, bet] as const,
  );
}

/** 伺服器在測試模式提供的狀態雜湊（保留最近 200 tick；沒有回 null）。 */
export async function serverHash(
  request: APIRequestContext,
  room: string,
  tick: number,
): Promise<string | null> {
  const res = await request.get(
    `/debug/hash?room=${encodeURIComponent(room)}&tick=${String(tick)}`,
  );
  if (res.status() === 404) return null;
  expect(res.status()).toBe(200);
  return (await res.text()).trim();
}

/** 失敗時把每頁的 publicState() 附到報告（L4：失敗時保存四頁狀態）。 */
export async function attachStates(pages: readonly Page[]): Promise<void> {
  for (const [i, p] of pages.entries()) {
    const state = await p
      .evaluate(() => JSON.stringify(window.__MR_TEST__?.publicState() ?? null))
      .catch((e: unknown) => `讀不到：${String(e)}`);
    await test.info().attach(`publicState-${String(i + 1)}.json`, {
      body: state,
      contentType: 'application/json',
    });
  }
}

/** 會讓扳機放開的事件，用 markShotsAt 記下它發生那一刻的發數。 */
export type ReleaseEvent = 'pointercancel' | 'portrait';

/**
 * 在頁面裡掛一次性的監聽：event 發生的那一刻記下目前開了幾發（client_seq 的最大值），用 shotsAtMark 讀回。
 * 監聽和頁面自己的處理落在同一次事件分派裡，中間不跑任何一幀，扳機來不及多開，所以記下的就是事件當下的發數。
 * 轉直向的媒體查詢照抄 main.ts；兩邊不一樣時監聽不會觸發，shotsAtMark 直接失敗，不會默默通過。
 */
export async function markShotsAt(page: Page, event: ReleaseEvent): Promise<void> {
  await page.evaluate((e) => {
    const root = document.documentElement;
    delete root.dataset['e2eShotsAt'];
    const mark = (): void => {
      const seqs = window.__MR_TEST__?.predictions().map((p) => p.clientSeq) ?? [];
      root.dataset['e2eShotsAt'] = String(Math.max(0, ...seqs));
    };
    if (e === 'pointercancel') {
      window.addEventListener('pointercancel', mark, { capture: true, once: true });
      return;
    }
    const mq = window.matchMedia('(orientation: portrait) and (max-width: 900px)');
    mq.addEventListener('change', mark, { once: true });
    Reflect.set(window, '__e2eMarkQuery', mq); // 留住參照：沒人參照的 MediaQueryList 可能被回收，監聽就不會觸發
  }, event);
}

/** markShotsAt 記下的發數；事件沒有發生時失敗。 */
export async function shotsAtMark(page: Page): Promise<number> {
  const v = await page.evaluate(() => document.documentElement.dataset['e2eShotsAt']);
  if (v === undefined) throw new Error('記號的事件沒有發生（轉直向的媒體查詢和 main.ts 不一樣？）');
  return Number(v);
}
