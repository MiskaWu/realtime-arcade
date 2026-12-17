// 局紀錄畫面的測試共用（驗收 g-gm-match-screen MS11）。測試沒有真的遊戲，只在最後一步換成樣例：
// 頁面送出的查詢先原樣交給真的服務，權限、示範身分、內容都驗過、走到「這款沒有接上局紀錄」（404 no_lookup）才換成
// platform/gm/testdata/matchlink_examples.json 的回應；其他的回應（例如 400、403）原樣還給頁面，測試就會紅。
import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';

/** 樣例裡的那位玩家。 */
export const PLAYER = '0c5b2f9e-7d1a-4e3b-9f2c-5a6b7c8d9e0f';
/** 樣例清單的三局：前兩局在第一頁，第三局在下一頁。 */
export const MATCHES = [
  '6f1e2d3c-4b5a-4968-8776-655443322110',
  '5e0d1c2b-3a49-4857-9665-544332211009',
  '4d9c0b1a-2938-4746-8554-433221100998',
] as const;

export interface Reply {
  status: number;
  json: Record<string, unknown>;
}
export interface Asked {
  kind: 'matches' | 'match';
  body: Record<string, string>;
}

interface Sample {
  name: string;
  status: number;
  reply: Record<string, unknown>;
}
const samples = (
  JSON.parse(
    readFileSync(new URL('../../testdata/matchlink_examples.json', import.meta.url), 'utf8'),
  ) as { cases: Sample[] }
).cases;

/** 樣例的回應，照名稱找；名稱改了就丟錯，不默默換成別的。 */
export const sample = (name: string): Reply => {
  const s = samples.find((c) => c.name.startsWith(name));
  if (s === undefined) {
    throw new Error(`matchlink_examples.json 沒有「${name}」`);
  }
  return { status: s.status, json: structuredClone(s.reply) };
};

/** 照樣例回應：清單兩頁，第一局有逐筆、第二局整局沒開火、第三局查不到。 */
export const fromSamples = ({ kind, body }: Asked): Reply => {
  if (kind === 'matches') {
    return sample(body['before'] ? '清單：下一頁' : '清單：一頁');
  }
  if (body['match'] === MATCHES[0]) {
    return sample('明細：這個座位的結算與退款');
  }
  if (body['match'] === MATCHES[1]) {
    return sample('明細：沒有結算也沒有退款');
  }
  return { status: 404, json: { code: 'no_match' } };
};

/** 把搶記憶體改成已接上（示範身分不能動），照預備站的樣子；要在開頁之前呼叫。 */
export const connectRush = async (page: Page): Promise<void> => {
  await page.route('**/v1/info', async (r) => {
    const res = await r.fetch();
    const body = (await res.json()) as {
      games: { id: string; connected: boolean; demo: boolean }[];
    };
    for (const g of body.games) {
      if (g.id === 'memory-rush') {
        g.connected = true;
        g.demo = false;
      }
    }
    await r.fulfill({ response: res, json: body });
  });
};

/** 接上搶記憶體並代替遊戲回答；回傳頁面送出過的查詢（含被服務擋下的）。 */
export const fakeRush = async (
  page: Page,
  answer: (q: Asked) => Reply | Promise<Reply> = fromSamples,
): Promise<Asked[]> => {
  const asked: Asked[] = [];
  await connectRush(page);
  await page.route(/\/v1\/match(es)?$/, async (r) => {
    const q: Asked = {
      kind: r.request().url().endsWith('/matches') ? 'matches' : 'match',
      body: r.request().postDataJSON() as Record<string, string>,
    };
    asked.push(q);
    const real = await r.fetch();
    const code = ((await real.json()) as { code?: string }).code;
    if (real.status() !== 404 || code !== 'no_lookup') {
      await r.fulfill({ response: real });
      return;
    }
    const a = await answer(q);
    await r.fulfill({ status: a.status, json: a.json });
  });
  return asked;
};

/** 台北的今天往前 ago 天（YYYY-MM-DD）。 */
export const day = (ago: number): string =>
  new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Taipei' }).format(
    new Date(Date.now() - ago * 86_400_000),
  );

/** 打開「局紀錄」，填識別碼與原因送出。 */
export const lookUp = async (page: Page, reason = '客訴 1024：派彩不對'): Promise<void> => {
  await page.click('#nav-matches');
  await page.fill('#m-player', PLAYER);
  await page.fill('#m-reason', reason);
  await page.click('#match-go');
};

/** 明細裡某一欄是數字的格子加起來（寫成字的不算），給「照欄位加總會不會多算」用。 */
export const columnSum = async (page: Page, field: 'bet' | 'payout'): Promise<number> => {
  const cells = await page.locator(`#shot-rows [data-f="${field}"]`).allTextContents();
  return cells
    .map((t) => t.trim().replaceAll(',', ''))
    .filter((t) => /^\d+$/.test(t))
    .reduce((n, t) => n + Number(t), 0);
};

/** 截圖與版面量測用的一天：六局、還有更舊的，第一局 14 發（總額和逐筆加得起來）；時間從現在往前排。 */
export const busyDay = ({ kind }: Asked): Reply => {
  const shots = (
    [
      ['memory-card', 5, 0],
      ['memory-card', 5, 10],
      ['ssd', 5, 0],
      ['', 5, 0],
      ['memory-module', 2, 10],
      ['refurb', 5, 0],
      ['memory-card', 1, 2],
      ['', 2, 0],
      ['gpu-boss', 5, 0],
      ['gpu-boss', 5, 500],
      ['ssd', 2, 20],
      ['memory-module', 5, 0],
      ['memory-card', 5, 10],
      ['refurb', 1, 0],
    ] as const
  ).map(([target, bet, payout], seq) => ({ seq, target, bet, payout }));
  const ended = Date.now() - 40 * 60_000;
  const at = (seq: number): number => ended - 80_000 + seq * 5_300;
  const build = 'v1.1.3';
  const hit = shots.filter((s) => s.target !== '');
  const sum = (f: (s: (typeof shots)[number]) => number): number =>
    hit.reduce((n, s) => n + f(s), 0);
  const row = (i: number, wagered: number, paid: number, score: number) => ({
    match: `${String(i + 1)}${MATCHES[0].slice(1)}`,
    ended_at: new Date(ended - i * 9.7 * 3_600_000).toISOString(),
    rules_version: 3,
    seat: (i * 2) % 4,
    score,
    chips: 1000 + paid - wagered,
    wagered,
    paid_out: paid,
  });
  const first = row(
    0,
    sum((s) => s.bet),
    sum((s) => s.payout),
    2210,
  );
  if (kind === 'match') {
    return {
      status: 200,
      json: {
        ...first,
        settlements: hit.map((s) => ({ ...s, at_ms: at(s.seq), build })),
        refunds: shots
          .filter((s) => s.target === '')
          .map((s) => ({ seq: s.seq, at_ms: at(s.seq), amount: s.bet, build })),
      },
    };
  }
  return {
    status: 200,
    json: {
      matches: [
        first,
        row(1, 412, 385, 1204),
        row(2, 690, 0, 310),
        row(3, 1288, 2140, 2466),
        row(4, 96, 96, 1000),
        row(5, 530, 498, 1120),
      ],
      next: 'older-page',
    },
  };
};
