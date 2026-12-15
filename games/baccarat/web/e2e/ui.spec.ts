// L4：每個畫面的版面、字的對比與「純積分，無儲值、無兌換」聲明（RULES.md「UI 門檻」、憲法第 12 條；
// docs/acceptance/h-ui-check.md、h-points-notice.md）。
// 版面交給 tools/uicheck 的全部規則（重疊、被蓋住、超出畫面、觸控目標、間距、字級、聲明）；鎖住的區域（inert）不量：
// 被框或遮罩蓋住的東西一律鎖住（L-820、L-821），沒鎖就會被「被蓋住」抓到。對比由 ./contrast.ts 用截圖量。
// U1 的五種視窗尺寸各開一位玩家，同一桌一起走過企劃書 §5 的狀態；遮罩、提示、暫停在瀏覽器和伺服器之間攔訊息做出來。
// 手機直拿（舞台轉 90 度）不在這裡：uicheck 用外框與版面尺寸的比例算縮放，旋轉後寬高對調，字級會被算成約 1.6px（實際是 1 倍）。
import { create, fromBinary, toBinary } from '@bufbuild/protobuf';
import type { MessageInitShape } from '@bufbuild/protobuf';
import { VIEWPORTS, expectUiClean, viewportOptions } from '@arcade/uicheck';
import type { Viewport } from '@arcade/uicheck';
import { expect, test } from '@playwright/test';
import type { Page, TestInfo, WebSocketRoute } from '@playwright/test';
import { PauseReason, VoidReason } from '../src/gen/baccarat/v1/common_pb';
import { ServerMessageSchema } from '../src/gen/baccarat/v1/realtime_pb';
import { contrastMisses } from './contrast';
import { betBanker, reachableOutsideModal, settleAnimations, waitPhase } from './helpers';

/** 瀏覽器和伺服器之間的開關。只管這一頁之後建立的連線。 */
interface Wire {
  /** 放行一開始擋住的伺服器訊息（擋住時畫面停在「連線中」）。 */
  readonly release: () => void;
  /** 丟掉伺服器回的 Pong：超過 6 秒沒有就是網路不穩。 */
  readonly dropPongs: (on: boolean) => void;
  /** 送一則假的伺服器訊息給瀏覽器。 */
  readonly inject: (init: MessageInitShape<typeof ServerMessageSchema>) => void;
  /** 用這個關線碼關掉目前的連線；之後新建的連線一建立也用它關掉（null 是照常接到伺服器）。 */
  readonly closeWith: (code: number | null) => void;
  /** 目前這一局的局號。 */
  readonly round: () => string;
}

async function wire(page: Page): Promise<Wire> {
  let held = true;
  /** 擋住期間的伺服器訊息：存成「之後再送」，放行時照順序送出。 */
  const buffered: (() => void)[] = [];
  let dropPongs = false;
  let closeCode: number | null = null;
  let current: WebSocketRoute | null = null;
  let round = '';
  await page.routeWebSocket(/\/v1\/ws$/, (ws) => {
    if (closeCode !== null) {
      void ws.close({ code: closeCode, reason: '' });
      return;
    }
    current = ws;
    const server = ws.connectToServer();
    ws.onMessage((m) => {
      server.send(m);
    });
    server.onMessage((m) => {
      if (typeof m !== 'string') {
        // 不是字串就是 Node 的 Buffer（tsconfig 沒有它的型別）。
        const msg = fromBinary(ServerMessageSchema, new Uint8Array(m as ArrayLike<number>));
        const p = msg.payload;
        if (p.case === 'roundOpened') round = p.value.roundId;
        if (p.case === 'tableSnapshot') round = p.value.roundId;
        if (dropPongs && p.case === 'pong') return;
      }
      if (held) {
        buffered.push(() => {
          ws.send(m);
        });
        return;
      }
      ws.send(m);
    });
  });
  return {
    release: () => {
      held = false;
      for (const send of buffered.splice(0)) send();
    },
    dropPongs: (on) => {
      dropPongs = on;
    },
    inject: (init) => {
      const bytes = toBinary(ServerMessageSchema, create(ServerMessageSchema, init));
      current?.send(Buffer.from(bytes));
    },
    closeWith: (code) => {
      closeCode = code;
      if (code !== null) void current?.close({ code, reason: '' });
      current = null;
    },
    round: () => round,
  };
}

interface Player {
  readonly v: Viewport;
  readonly page: Page;
  readonly wire: Wire;
}

/** 已經開著牌桌，等到下一局剛開始收注（不重新載入，和 helpers 的 joinAtRoundStart 不同）。 */
async function nextRoundStart(page: Page): Promise<void> {
  await expect(page.locator('.stage')).toHaveAttribute(
    'data-phase',
    /open|closing|dealing|result/,
    {
      timeout: 20_000,
    },
  );
  await expect(page.locator('.stage')).not.toHaveAttribute('data-phase', 'open', {
    timeout: 30_000,
  });
  await waitPhase(page, 'open');
}

/** 鎖住的區域（inert）玩家碰不到，不量；被蓋住的東西沒鎖，就會被 occluded 抓到。 */
const UI = { exclude: '[inert]' } as const;

/** 量一個畫面：版面的全部規則，加上字的對比；動畫先跑完或暫停（settleAnimations）。 */
async function uiClean(page: Page, info: TestInfo, name: string) {
  await page.evaluate(settleAnimations);
  await expectUiClean(page, info, name, UI);
  expect(await contrastMisses(page), `對比 ${name}`).toEqual([]);
}

/** 每位玩家在同一個狀態量一次；狀態名寫進報告的附件名。 */
async function uiEverywhere(players: readonly Player[], info: TestInfo, state: string) {
  for (const p of players) await uiClean(p.page, info, `${state}@${p.v.name}`);
}

/** 框開著時，框外沒有按得到或 Tab 得到的東西（L-820）。 */
async function onlyModalReachable(players: readonly Player[], state: string) {
  for (const p of players) {
    expect(await reachableOutsideModal(p.page), `${state}@${p.v.name}`).toEqual([]);
  }
}

/** 遮罩的標題；量之前和量之後都要是這個，確定量到的是這個畫面（重連會在幾種遮罩之間切換）。 */
async function uiOnOverlay(players: readonly Player[], info: TestInfo, title: string) {
  for (const p of players) {
    const over = p.page.locator('[data-h=over-title]');
    await expect(async () => {
      await expect(over).toHaveText(title, { timeout: 1_000 });
      await uiClean(p.page, info, `${title}@${p.v.name}`);
      await expect(over).toHaveText(title, { timeout: 0 });
    }).toPass({ timeout: 20_000 });
  }
}

test('每個畫面的版面、對比與純積分聲明：五種視窗尺寸 × 企劃書 §5 的狀態', async ({
  browser,
}, info) => {
  test.setTimeout(300_000);
  const baseURL = info.project.use.baseURL;
  if (baseURL === undefined) throw new Error('playwright.config.ts 沒有設 baseURL');
  const players: Player[] = [];
  for (const v of VIEWPORTS) {
    const ctx = await browser.newContext({ ...viewportOptions(v), baseURL });
    const page = await ctx.newPage();
    players.push({ v, page, wire: await wire(page) });
  }
  const all = (f: (p: Player) => Promise<void>) => Promise.all(players.map(f));

  // 載入中：連上了，伺服器的訊息先擋著
  await all(async (p) => {
    await p.page.goto('./');
    await expect(p.page.locator('[data-h=over-title]')).toHaveText('連線中');
  });
  await uiOnOverlay(players, info, '連線中');
  for (const p of players) p.wire.release();

  // 一局照常走：下注中（押了一注）、發牌中、結果
  await all((p) => nextRoundStart(p.page));
  await all((p) => betBanker(p.page));
  await uiEverywhere(players, info, '下注中');

  // 押了注之後按「回大廳」先問一次（離開確認），按「留在這局」關掉
  await all(async (p) => {
    await p.page.getByTestId('lobby-link').click();
    await expect(p.page.getByRole('alertdialog')).toBeVisible();
  });
  await uiEverywhere(players, info, '離開確認');
  await onlyModalReachable(players, '離開確認');
  await all(async (p) => {
    await p.page.getByRole('button', { name: '留在這局' }).click();
    await expect(p.page.getByRole('alertdialog')).toBeHidden();
  });
  await all((p) => waitPhase(p.page, 'dealing'));
  await uiEverywhere(players, info, '發牌中');
  await all((p) => waitPhase(p.page, 'result'));
  await uiEverywhere(players, info, '結果');

  // 驗算面板：最近的局、驗算結果
  await all(async (p) => {
    await p.page.getByTestId('records').click();
    await expect(
      p.page.getByTestId('verify-panel').getByRole('heading', { name: '最近的局' }),
    ).toBeVisible();
  });
  await uiEverywhere(players, info, '驗算面板清單');
  await onlyModalReachable(players, '驗算面板清單');
  await all(async (p) => {
    const panel = p.page.getByTestId('verify-panel');
    await panel.locator('.rows button').filter({ hasText: '可驗算' }).first().click();
    await panel.getByRole('button', { name: '驗算這一局' }).click();
    await expect(panel.getByTestId('verdict')).toContainText('相符');
  });
  await uiEverywhere(players, info, '驗算結果');
  await onlyModalReachable(players, '驗算結果');
  await all(async (p) => {
    await p.page.keyboard.press('Escape');
    await expect(p.page.getByTestId('verify-panel')).toBeHidden();
  });

  // 下一局：網路不穩（Pong 停了 6 秒，暫停下注）
  await all((p) => waitPhase(p.page, 'open'));
  for (const p of players) p.wire.dropPongs(true);
  await all((p) => expect(p.page.getByText('網路不穩').first()).toBeVisible({ timeout: 10_000 }));
  await uiEverywhere(players, info, '網路不穩');
  for (const p of players) p.wire.dropPongs(false);

  // 本局作廢（提示條）：假的作廢訊息，局號用目前這一局
  for (const p of players) {
    p.wire.inject({
      payload: {
        case: 'roundVoided',
        value: { roundId: p.wire.round(), reason: VoidReason.INTERNAL, seed: new Uint8Array(32) },
      },
    });
  }
  await all((p) => expect(p.page.getByText('本局作廢，積分已退回')).toBeVisible());
  await uiEverywhere(players, info, '本局作廢');

  // 牌桌暫停（遮罩）
  for (const p of players) {
    p.wire.inject({ payload: { case: 'tablePaused', value: { reason: PauseReason.MAINTENANCE } } });
  }
  await uiOnOverlay(players, info, '牌桌暫停');

  // 重新連線中：關掉連線，之後每次重連一建立就關（4000 不在關線碼表裡，照退避重試）
  for (const p of players) p.wire.closeWith(4000);
  await uiOnOverlay(players, info, '重新連線中');

  // 在別的分頁開著（4009，不再重連）
  for (const p of players) p.wire.closeWith(4009);
  await uiOnOverlay(players, info, '在別的分頁開著');

  // 有新版本（4004）：按「在這裡繼續」重新開始，這次的連線被告知版本太舊
  for (const p of players) p.wire.closeWith(4004);
  await all((p) => p.page.getByRole('button', { name: '在這裡繼續' }).click());
  await uiOnOverlay(players, info, '有新版本');

  await all((p) => p.page.context().close());
});
