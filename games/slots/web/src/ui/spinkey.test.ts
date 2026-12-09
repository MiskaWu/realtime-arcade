import { expect, test } from 'vitest';
import { REARM_MS, SpinKey } from './spinkey';

const clock = () => {
  let t = 0;
  return { now: () => t, wait: (ms: number) => (t += ms) };
};

// 換成略過之後 1,200 毫秒（觸發的展示）、略過換回旋轉之後 2,000 毫秒（結果留在畫面上）才收。
const ARM = { 'spin>skip': 1200, 'skip>spin': 2000 } as const;

// 介面審查：連點「略過播放」，第二下落在換回來的「旋轉」上開了新局、扣了分。
test('鍵換了意思之後一段時間不收：連點的第二下不會落到新的意思上', () => {
  const c = clock();
  const k = new SpinKey(c.now);
  c.wait(5000);
  expect(k.ready()).toBe(true);
  k.set('restart');
  expect(k.ready()).toBe(false);
  expect(k.wait()).toBe(REARM_MS);
  c.wait(REARM_MS - 1);
  expect(k.ready()).toBe(false);
  c.wait(1);
  expect(k.ready()).toBe(true);
  expect(k.wait()).toBe(0);
});

// 介面審查（第二輪）：照平常的節奏點旋轉，觸發後 0.7 秒那一下把整段免費遊戲略過，
// 結果 2.6 秒後就被下一局清掉。等待時間照「從哪個意思換到哪個意思」查表，不寫特例。
test('觸發的展示期間不收略過；有免費遊戲的局結束後，結果停一段時間才收下一局', () => {
  const c = clock();
  const k = new SpinKey(c.now, ARM);
  c.wait(5000);
  k.set('skip'); // 基本局停好、觸發
  c.wait(700); // 節奏點擊落在展示期間
  expect(k.ready()).toBe(false);
  expect(k.wait()).toBe(500);
  c.wait(500);
  expect(k.ready()).toBe(true); // 第 1 轉開始轉，略過才收
  k.set('spin'); // 略過或播完
  c.wait(1999);
  expect(k.ready()).toBe(false);
  c.wait(1);
  expect(k.ready()).toBe(true);
  k.set('restart'); // 表上沒有的換法用預設
  expect(k.wait()).toBe(REARM_MS);
});

test('意思沒變就照常收：一般的局連續按旋轉不受影響', () => {
  const c = clock();
  const k = new SpinKey(c.now, ARM);
  expect(k.ready()).toBe(true); // 剛載入的旋轉鍵不用等
  for (let i = 0; i < 5; i++) {
    k.set('spin');
    expect(k.ready()).toBe(true);
    c.wait(10);
  }
});
