// 閃光量測的錄影（game-rules §12.3「閃光」；驗收 c-slots-fx F22）：不是測試，是 tools/flash/run.sh 叫的錄影機。
// 平常的 L4 一律略過；有設 FLASH_DIR 才在預備站的設定下轉一局，用 Chrome 的畫面串流（screencast）存下每一幀，
// 並記下按旋轉、轉動、停輪、慶祝、主題角色進出場的時刻（marks.json），給量測分段用。
// 預設錄第三款的頂級（360 倍、巨獎時晶洞守衛切入）：種子的來歷見 fx-geode.spec.ts。
import { test } from '@playwright/test';
import { open } from '../helpers';

/** tsconfig 沒有 Node 型別（只有瀏覽器的），這裡只宣告用到的部分；寫檔用 Node 內建的 fs，不 import 才不需要 Node 型別。 */
interface Fs {
  mkdirSync(path: string, options: { recursive: true }): unknown;
  writeFileSync(path: string, data: string, encoding: 'base64' | 'utf8'): void;
}
declare const process: {
  env: {
    FLASH_DIR?: string;
    FLASH_TITLE?: string;
    FLASH_SEED?: string;
    FLASH_TAG?: string;
    FLASH_MS?: string;
  };
  getBuiltinModule(id: 'node:fs'): Fs;
};

const DIR = process.env.FLASH_DIR ?? '';
const TITLE = process.env.FLASH_TITLE ?? 'neon-geode';
const SEED = process.env.FLASH_SEED ?? '00000000000000000000000000000a65';
const TAG = process.env.FLASH_TAG ?? 'top';
/** 按下旋轉之後錄多久（毫秒）：頂級要跑 10 秒、停 3 秒再收掉。 */
const MS = Number(process.env.FLASH_MS ?? '17000');

type Marks = Record<string, number>;

test('錄一局給閃光量測', async ({ page }, info) => {
  test.skip(DIR === '', '只在 tools/flash/run.sh 設了 FLASH_DIR 時錄影');
  test.setTimeout(MS + 60_000);
  const fs = process.getBuiltinModule('node:fs');
  const out = `${DIR}/${TAG}-${info.project.name.replace('staging-', '')}`;
  fs.mkdirSync(out, { recursive: true });
  await open(page, `?title=${TITLE}&test_seed=${SEED}`);
  await page.waitForTimeout(400);
  const cdp = await page.context().newCDPSession(page);
  let n = 0;
  cdp.on('Page.screencastFrame', (f) => {
    const at = String(f.metadata.timestamp ?? 0);
    fs.writeFileSync(`${out}/${String(n++).padStart(5, '0')}-${at}.jpg`, f.data, 'base64');
    void cdp.send('Page.screencastFrameAck', { sessionId: f.sessionId });
  });
  const vp = page.viewportSize() ?? { width: 1280, height: 720 };
  await cdp.send('Page.startScreencast', {
    format: 'jpeg',
    quality: 92,
    maxWidth: vp.width,
    maxHeight: vp.height,
    everyNthFrame: 1,
  });
  // 時刻和畫面串流的時間戳同一個時鐘（秒）
  await page.evaluate(() => {
    const w = window as unknown as { marks: Record<string, number> };
    w.marks = {};
    const now = (): number => (performance.timeOrigin + performance.now()) / 1000;
    const vis = (q: string): boolean =>
      (document.querySelector(q)?.getClientRects().length ?? 0) > 0;
    const mark = (k: string): void => {
      w.marks[k] ??= now();
    };
    document.querySelector('button.spin')?.addEventListener(
      'click',
      () => {
        mark('click');
      },
      { capture: true },
    );
    const tick = (): void => {
      if (w.marks['click'] !== undefined) {
        if (document.querySelector('.g.rolling') !== null) mark('roll');
        else if (w.marks['roll'] !== undefined) mark('landed');
      }
      if (vis('.fx')) mark('fx');
      else if (w.marks['fx'] !== undefined) mark('fxEnd');
      if (vis('.fx-cutin')) mark('cutin');
      else if (w.marks['cutin'] !== undefined) mark('cutinEnd');
      requestAnimationFrame(tick);
    };
    tick();
  });
  await page.locator('button.spin').click();
  await page.waitForTimeout(MS);
  await cdp.send('Page.stopScreencast');
  const marks = await page.evaluate(() => (window as unknown as { marks: Marks }).marks);
  fs.writeFileSync(`${out}/marks.json`, JSON.stringify(marks), 'utf8');
});
