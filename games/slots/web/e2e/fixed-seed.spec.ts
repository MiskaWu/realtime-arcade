// L4 的固定種子（playwright.config.ts 的 MR_TEST_SERVER_SEED、網址的 test_seed）：兩個互不相干的新玩家，
// 第一局的承諾、玩家種子、盤面與贏分完全相同；之後的 e2e（例如第三款的觸發）靠這個把結果排在前幾局。
import { expect, test } from '@playwright/test';
import { TEST_CLIENT_SEED, lastRound, open, spin } from './helpers';

test('固定種子讓兩個新玩家的第一局完全相同', async ({ browser }) => {
  const rounds = [];
  for (let i = 0; i < 2; i++) {
    const ctx = await browser.newContext();
    const page = await ctx.newPage();
    await open(page, `?test_seed=${TEST_CLIENT_SEED}`);
    await spin(page);
    rounds.push(await lastRound(page));
    await ctx.close();
  }
  const [a, b] = rounds;
  expect(a?.seeds).toContain(TEST_CLIENT_SEED);
  expect(b).toEqual(a);
});
