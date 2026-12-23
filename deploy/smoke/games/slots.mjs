// L6：老虎機的手機一局（由 deploy/smoke/l6.sh 呼叫；介面和 memory-rush.mjs 相同）。
// 用法：pnpm -C games/slots/web exec node <repo>/deploy/smoke/games/slots.mjs <網址> <產物目錄>
// <網址> 是頁面網址，要以 / 結尾（例如 https://<網域>/slots/；l6.sh 會補上），前端以它為服務根解析 v1/…。
// 照真人操作：等旋轉鍵可以按、選線注 2、按旋轉、等停輪與慶祝揭曉（頁面的 aria-busy 變回 false），畫面上的餘額要等於轉前減總押注加贏分；
// 再重新整理，餘額要和停輪後相同（積分在伺服器）。
// 首頁就緒後印出 testhook absent／present（l6.sh 判讀）；老虎機的前端沒有測試鉤子，這裡照約定檢查 __MR_TEST__。
// Playwright 由該款前端套件提供（版本鎖在 games/slots/web/package.json），以工作目錄解析，不另裝一份。
import { mkdirSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
import { watchCsp } from "../csp.mjs";

const require = createRequire(join(process.cwd(), "package.json"));
const { chromium, devices } = require("@playwright/test");

const [base, outDir] = process.argv.slice(2);
if (!base || !outDir) {
  console.error("用法：slots.mjs <網址> <產物目錄>");
  process.exit(2);
}
const noticePending = process.env.L6_NOTICE_PENDING === "1";
const LINE_BET = 2;
const BET_UNITS = 10; // 10 條線，總押注 = 線注 × 10（games/slots/docs/spec/titles/neon-orchard.md）
const WIN_TIMEOUT_MS = 20_000; // 最大的獎跑分 10 秒，留一倍
mkdirSync(outDir, { recursive: true });

const { defaultBrowserType: _ignored, ...phone } =
  devices["iPhone 15 landscape"];
const log = (msg) => console.log(`[L6 slots] ${msg}`);
const num = (s) => Number(String(s).replaceAll(",", ""));

const browser = await chromium.launch();
const context = await browser.newContext({
  ...phone,
  recordVideo: { dir: outDir, size: phone.viewport },
});
const page = await context.newPage();
const reportCsp = await watchCsp(page); // 內容安全政策的違規（#114 P-06），一局結束後印給 l6.sh
const errors = [];
page.on("pageerror", (e) => errors.push(String(e)));

const spin = page.getByTestId("spin");
const ready = () =>
  page.waitForFunction(
    () =>
      document
        .querySelector('[data-testid="spin"]')
        ?.getAttribute("aria-disabled") === "false",
    null,
    { timeout: 30_000 },
  );
const balance = async () =>
  num(await page.getByTestId("balance").textContent());

let ok = false;
try {
  await page.goto(base);
  await ready();
  log("首頁就緒");
  const hook = await page.evaluate(() => typeof window.__MR_TEST__);
  console.log(hook === "undefined" ? "testhook absent" : "testhook present");
  if (!noticePending) {
    const visible = await page
      .getByTestId("points-only-notice")
      .isVisible()
      .catch(() => false);
    console.log(visible ? "notice ok" : "notice missing");
  }
  await page.screenshot({ path: join(outDir, "1-ready.png") });

  // 完全比對：「線注 1」會部分比對到「線注 10」
  await page.getByRole("button", { name: `線注 ${LINE_BET}`, exact: true }).tap();
  const before = await balance();
  await spin.tap();
  await page.waitForTimeout(300);
  await page.screenshot({ path: join(outDir, "2-spinning.png") });
  await ready();
  // 中獎時餘額和贏分欄要等慶祝跑完（或略過、減少動態）才寫上贏分，跑分中贏分欄是跑到一半的數字或「跑分中」
  // （games/slots/docs/spec/game-rules.md §12.3）。這裡不猜時序：頁面在餘額還沒對上帳時標 aria-busy="true"，
  // 等它變回 false 才讀兩欄。跑分剛開始那一格贏分欄是 0、餘額也還沒加，數字本身對得上，只看數字會誤過（lessons L-1610）。
  // 等到上限還沒對上帳就失敗，不吞掉（lessons L-041）。
  await page.waitForFunction(
    () =>
      document
        .querySelector('[data-testid="balance"]')
        ?.getAttribute("aria-busy") === "false",
    null,
    { timeout: WIN_TIMEOUT_MS },
  );
  const after = await balance();
  const won = num(await page.getByTestId("win").textContent());
  await page.screenshot({ path: join(outDir, "3-result.png") });
  log(`餘額 ${before} → ${after}（總押注 ${LINE_BET * BET_UNITS}、贏 ${won}）`);
  if (!Number.isInteger(won) || after !== before - LINE_BET * BET_UNITS + won)
    throw new Error(
      `餘額對不上：${before} - ${LINE_BET * BET_UNITS} + ${won} ≠ ${after}`,
    );

  await page.reload();
  await ready();
  const reloaded = await balance();
  await page.screenshot({ path: join(outDir, "4-reloaded.png") });
  if (reloaded !== after)
    throw new Error(`重新整理後餘額 ${reloaded}，停輪後是 ${after}`);
  log("重新整理後餘額相同");
  if (errors.length > 0) throw new Error(`頁面錯誤：${errors.join("；")}`);
  ok = true;
} catch (e) {
  console.error(
    `[L6 slots] 失敗：${e instanceof Error ? e.message : String(e)}`,
  );
  await page.screenshot({ path: join(outDir, "failed.png") }).catch(() => {});
} finally {
  await reportCsp();
  await context.close();
  await browser.close();
}
process.exit(ok ? 0 : 1);
