// 一局的演出（art-direction §6、§6.1；docs/acceptance/h-fx-baccarat.md）：停止下注、先翻閒再翻莊、報點、瞇牌、
// 結果的順序（積分與路單在籌碼到了才變）、略過、重新整理不補播、減少動態。發牌換成五張牌的局（helpers.fiveCardRound），
// 勝方照伺服器的那一局，結果與積分都對得上。
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import {
  betBanker,
  fiveCardRound,
  joinAtRoundStart,
  pressSqueeze,
  slowBetChip,
  waitNextRound,
  waitPhase,
} from './helpers';

interface Log {
  /** 每次牌桌有變化時的樣子：兩邊翻開幾張、報點的字、主按鈕的字、積分、正在落下的珠幾顆、飛的籌碼幾枚。 */
  readonly snaps: string[];
  /** 出現過的翻牌動畫名稱。 */
  readonly anims: string[];
}

/**
 * 在頁面裡記下牌桌的每一次變化（輪詢會漏掉只出現幾百毫秒的狀態）。
 * 先等畫面上沒有在飛的籌碼才開始記：下注的那枚和派彩的長得一樣，混進來會被當成派彩（L-827）。
 */
async function record(page: Page): Promise<void> {
  await expect(page.locator('.fly')).toHaveCount(0);
  await page.evaluate(() => {
    const log: Log = { snaps: [], anims: [] };
    (window as unknown as { __show: Log }).__show = log;
    const count = (sel: string): number => document.querySelectorAll(sel).length;
    const say = (sel: string): string => document.querySelector(sel)?.textContent ?? '';
    const stage = document.querySelector('.stage');
    if (stage === null) throw new Error('沒有牌桌');
    new MutationObserver(() => {
      const snap = [
        `P${String(count('[data-cards=P] .card:not(.back)'))}B${String(count('[data-cards=B] .card:not(.back)'))}`,
        say('[data-call=P]'),
        say('[data-call=B]'),
        say('[data-act=main]'),
        `bal:${say('[data-h=balance]')}`,
        `drop${String(count('.dots i.drop'))}`,
        `fly${String(count('.fly'))}`,
      ].join('|');
      if (log.snaps[log.snaps.length - 1] !== snap) log.snaps.push(snap);
      for (const c of document.querySelectorAll<HTMLElement>('.card.new')) {
        log.anims.push(getComputedStyle(c).animationName);
      }
    }).observe(stage, {
      childList: true,
      subtree: true,
      characterData: true,
      attributes: true,
      attributeFilter: ['class'],
    });
  });
}

const logOf = (page: Page): Promise<Log> =>
  page.evaluate(() => (window as unknown as { __show: Log }).__show);

/** 瞇牌裡超出中欄的東西（牌、說明、倒數、按鈕）；都裝得下就是空的。 */
const squeezeOverflow = (page: Page): Promise<string[]> =>
  page.evaluate(() => {
    const core = document.querySelector('.sq')?.getBoundingClientRect();
    if (core === undefined) return ['沒有瞇牌'];
    return ['.sqc', '.sqh', '.sqt', '.sqo'].filter((sel) => {
      const r = document.querySelector(sel)?.getBoundingClientRect();
      return (
        r === undefined ||
        r.height === 0 ||
        r.top < core.top ||
        r.bottom > core.bottom ||
        r.left < core.left ||
        r.right > core.right
      );
    });
  });

const peelOf = (page: Page): Promise<number> =>
  page.evaluate(() => {
    const box = document.querySelector<HTMLElement>('.sq');
    return Number(box?.style.getPropertyValue('--peel') ?? 'NaN');
  });

test('停止下注、先翻閒再翻莊、報點；瞇牌按住慢慢掀開、直接開；結果依序，籌碼到了積分與路單才變', async ({
  page,
}) => {
  const deal = await fiveCardRound(page);
  const bet = await slowBetChip(page);
  await joinAtRoundStart(page);
  await betBanker(page);
  expect(await bet.slowed()).toBe(true);
  const balance = page.locator('[data-h=balance]');
  const before = (await balance.textContent()) ?? '';
  await record(page);
  deal.arm();
  await expect(page.locator('[data-h=stop]')).toBeVisible({ timeout: 20_000 });

  // 瞇牌：補牌的牌背發出時放大在中欄，牌位上先不放。
  const sq = page.locator('.sq');
  await pressSqueeze(page);
  expect(deal.swapped()).toBe(true);
  await expect(page.locator('[data-cards=P] .card')).toHaveCount(2);
  await expect(sq).toHaveAttribute('data-state', 'peek');
  await expect(page.locator('[data-h=sq-left]')).toContainText('秒後自動開');
  // 按住會慢慢掀開；放開就停，牌位上還是兩張。
  await expect.poll(() => peelOf(page)).toBeGreaterThan(0);
  await page.mouse.up();
  const peel = await peelOf(page);
  expect(peel).toBeLessThan(1);
  await expect(page.locator('[data-cards=P] .card:not(.back)')).toHaveCount(2);
  await page.locator('[data-act=sq-open]').click();
  await expect(sq).toBeHidden();
  await expect(page.locator('[data-cards=P] .card:not(.back)')).toHaveCount(3);

  // 結果：勝方亮、主按鈕是略過；演完回到下一局。
  const main = page.locator('[data-act=main]');
  await expect(main).toHaveText('略過', { timeout: 5_000 });
  await expect(page.locator('[data-mood=win]')).toHaveCount(1);
  await waitNextRound(page);

  const { snaps } = await logOf(page);
  const firstBanker = snaps.findIndex((s) => /^P\dB[1-9]/.test(s));
  const playerTwo = snaps.findIndex((s) => s.startsWith('P2B0'));
  expect(playerTwo, snaps.join('\n')).toBeGreaterThanOrEqual(0);
  expect(firstBanker, snaps.join('\n')).toBeGreaterThan(playerTwo);
  expect(snaps.some((s) => s.includes('|閒 5 點|'))).toBe(true);
  expect(snaps.some((s) => s.includes('莊 6 點'))).toBe(true);
  // 籌碼飛過之後才落下路單最新一顆；積分有變的話，跟落下是同一刻（落下只有 350 ms，看記錄不輪詢）。
  const skipAt = snaps.findIndex((s) => s.includes('|略過|'));
  const flyAt = snaps.findIndex((s) => /fly[1-9]/.test(s));
  const dropAt = snaps.findIndex((s) => s.includes('|drop1|'));
  const paidAt = snaps.findIndex((s) => !s.includes(`|bal:${before}|`));
  expect(skipAt, snaps.join('\n')).toBeGreaterThan(playerTwo);
  expect(flyAt, snaps.join('\n')).toBeGreaterThan(skipAt);
  expect(dropAt, snaps.join('\n')).toBeGreaterThan(flyAt);
  if (paidAt >= 0) expect(paidAt, snaps.join('\n')).toBe(dropAt);
});

test('沒按住就照常翻開；略過直接跳到最後，路單不落、結果照樣出來', async ({ page }) => {
  const deal = await fiveCardRound(page);
  await joinAtRoundStart(page);
  await betBanker(page);
  deal.arm();
  const sq = page.locator('.sq');
  await expect(sq).toHaveAttribute('data-state', 'offer', { timeout: 20_000 });
  await expect(sq).toBeHidden({ timeout: 3_000 });
  await expect(page.locator('[data-cards=P] .card:not(.back)')).toHaveCount(3);
  const main = page.locator('[data-act=main]');
  await expect(main).toHaveText('略過', { timeout: 5_000 });
  await main.click();
  await expect(main).toContainText('下一局', { timeout: 1_000 });
  await expect(page.locator('[data-h=amount]')).not.toBeEmpty();
  await expect(page.locator('.dots i.drop')).toHaveCount(0);
});

test('發牌中重新整理：不補播，結果一到就是最後的樣子', async ({ page }) => {
  await joinAtRoundStart(page);
  await betBanker(page);
  await waitPhase(page, 'dealing');
  await page.reload();
  await record(page);
  await waitPhase(page, 'result');
  await expect(page.locator('[data-act=main]')).toContainText('下一局');
  await expect(page.locator('[data-h=amount]')).not.toBeEmpty();
  const { snaps } = await logOf(page);
  expect(
    snaps.every((s) => !s.includes('|略過|') && s.endsWith('fly0')),
    snaps.join('\n'),
  ).toBe(true);
});

test('減少動態：籌碼不飛、牌不翻轉只淡入，瞇牌分三段掀開；手機橫放的最小尺寸裝得下瞇牌', async ({
  page,
}) => {
  await page.setViewportSize({ width: 844, height: 390 });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  const deal = await fiveCardRound(page);
  await joinAtRoundStart(page);
  await betBanker(page);
  await record(page);
  deal.arm();
  const sq = page.locator('.sq');
  await pressSqueeze(page);
  await expect(sq).toHaveAttribute('data-state', 'peek');
  expect(await squeezeOverflow(page)).toEqual([]);
  await expect.poll(() => peelOf(page)).toBeGreaterThan(0);
  const peel = await peelOf(page);
  expect(
    [1 / 3, 2 / 3, 1].some((x) => Math.abs(x - peel) < 0.01),
    String(peel),
  ).toBe(true);
  await page.mouse.up();
  // 按住 1.5 秒就掀到底、自己開了；還沒開才按「直接開」。
  if (await sq.isVisible()) await page.locator('[data-act=sq-open]').click();
  await waitNextRound(page);
  const { snaps, anims } = await logOf(page);
  expect(
    snaps.every((s) => s.endsWith('fly0')),
    snaps.join('\n'),
  ).toBe(true);
  expect(anims.length).toBeGreaterThan(0);
  expect(new Set(anims)).toEqual(new Set(['fadein']));
});

/** 同一格畫面裡，牌桌演到哪、打開的「紀錄」露到哪。 */
interface Frame {
  readonly phase: string;
  readonly squeezing: boolean;
  /** 牌桌翻開幾張、紀錄裡畫了幾張。 */
  readonly table: number;
  readonly record: number;
  /** 牌桌的結果字（籌碼到了才有）。 */
  readonly amount: string;
  /** 紀錄面板的標題（打開一局時是局名）、整面的字，與路單按鈕給讀屏軟體的文字。 */
  readonly title: string;
  readonly panel: string;
  readonly road: string;
}

/** 每一格畫面記一次，樣子沒變就不重複記。 */
async function watchRecord(page: Page): Promise<void> {
  await page.evaluate(() => {
    const frames: Frame[] = [];
    (window as unknown as { __frames: Frame[] }).__frames = frames;
    const count = (sel: string): number => document.querySelectorAll(sel).length;
    const say = (sel: string): string => document.querySelector(sel)?.textContent ?? '';
    const look = (): void => {
      const f: Frame = {
        phase: document.querySelector<HTMLElement>('.stage')?.dataset['phase'] ?? '',
        squeezing: document.querySelector<HTMLElement>('.sq')?.hidden === false,
        table: count('[data-cards] .card:not(.back)'),
        record: count('.vsheet .hand .cd'),
        amount: say('[data-h=amount]'),
        title: say('#vs-title'),
        panel: say('.vsheet'),
        road: document.querySelector('.dots')?.getAttribute('aria-label') ?? '',
      };
      if (JSON.stringify(frames[frames.length - 1]) !== JSON.stringify(f)) frames.push(f);
      requestAnimationFrame(look);
    };
    look();
  });
}

const framesOf = (page: Page): Promise<Frame[]> =>
  page.evaluate(() => (window as unknown as { __frames: Frame[] }).__frames);

/** 打開「紀錄」、點最上面（這一局），等到整局的結果出來；回傳局名與打開之後的每一格。 */
async function openRecord(page: Page): Promise<{ label: string; frames: Frame[] }> {
  const sheet = page.locator('.vsheet');
  await watchRecord(page);
  await page.getByTestId('records').click();
  const row = sheet.locator('.rows button').first();
  await expect(row).toContainText('進行中');
  await row.click();
  const label = (await sheet.locator('#vs-title').textContent()) ?? '';
  expect(label).toMatch(/^第 .+ 局$/);
  await expect(page.locator('[data-h=amount]')).not.toBeEmpty({ timeout: 15_000 });
  await expect(sheet.locator('.hand .ann')).toContainText('公布');
  const frames = await framesOf(page);
  return { label, frames: frames.filter((f) => f.title === label) };
}

/** 牌桌還沒演到的，紀錄與路單按鈕都不能先露出來。 */
function expectNoLead(label: string, frames: readonly Frame[]): void {
  const told = (f: Frame): boolean => /公布|閒勝|莊勝|和局/.test(f.panel);
  const lead = frames.filter(
    (f) => f.record > f.table || (f.amount === '' && (told(f) || f.road.includes(label))),
  );
  expect(lead).toEqual([]);
  expect(frames.some((f) => f.amount !== '' && told(f) && f.road.includes(label))).toBe(true);
}

test('發牌中、瞇牌中打開「紀錄」：只看得到牌桌翻開的牌，勝負、輸贏、路單的按鈕都等籌碼到了才出現', async ({
  page,
}) => {
  test.setTimeout(150_000);
  const deal = await fiveCardRound(page);
  await joinAtRoundStart(page);
  await betBanker(page);
  await waitPhase(page, 'dealing');
  const plain = await openRecord(page);
  expectNoLead(plain.label, plain.frames);
  // 牌一張一張跟著牌桌出現，不是等全部翻完。
  expect(new Set(plain.frames.map((f) => f.record)).size).toBeGreaterThanOrEqual(4);

  await page.keyboard.press('Escape');
  await waitPhase(page, 'open');
  await betBanker(page);
  deal.arm();
  await pressSqueeze(page);
  expect(deal.swapped()).toBe(true);
  await expect(page.locator('.sq')).toHaveAttribute('data-state', 'peek');
  await page.mouse.up();
  const peek = await openRecord(page);
  expectNoLead(peek.label, peek.frames);
  // 結果與種子已經到了、牌還沒開：紀錄照樣只有四張。
  const waiting = peek.frames.filter((f) => f.squeezing && f.phase === 'result');
  expect(waiting.length).toBeGreaterThan(0);
  expect(waiting.map((f) => f.record)).toEqual(waiting.map(() => 4));
});
