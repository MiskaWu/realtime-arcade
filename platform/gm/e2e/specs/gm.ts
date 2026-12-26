// 測試共用：每個測試自己起一個 GM 服務（記憶體替身的帳本）。預設是預備站的設定（MR_STAGE=next、掛測試帳號）；
// 測試用 test.use({ stage: 'prod' }) 換成正式站的設定（MR_STAGE=prod、只有示範身分、不給帳號設定）。
// 服務每個來源每分鐘只收 10 次登入、30 次寫入，資料也會互相影響，所以不共用一個服務。
// 測試帳號的金鑰每次現場產生、只留在這個行程的記憶體；寫到磁碟的只有雜湊（帳號設定檔），測試結束就刪。
import { spawn, type ChildProcess } from 'node:child_process';
import { createHash, randomBytes, randomUUID } from 'node:crypto';
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { test as base, expect, type Page } from '@playwright/test';

const root = fileURLToPath(new URL('../../../../', import.meta.url));
/** make 的 l4-platform-gm 與 gm-shots 先建好這個執行檔。 */
const BINARY = join(root, 'bin', 'gm-server');

/** 五個測試帳號：營運、客服、兩個核准（決定彼此的申請要兩個人）、檢視。 */
export const ACCOUNTS = {
  ops: { id: 'ops-test', name: '營運測試', role: 'operator' },
  sup: { id: 'sup-test', name: '客服測試', role: 'support' },
  apv: { id: 'apv-test', name: '核准測試', role: 'approver' },
  apv2: { id: 'apv-two', name: '核准二號', role: 'approver' },
  view: { id: 'view-test', name: '檢視測試', role: 'viewer' },
} as const;
export type Who = keyof typeof ACCOUNTS;
/** 服務的環境：預備站收正式帳號；正式站只有示範身分，給了帳號設定就起不來（ADR-0005 決策 5）。 */
export type Stage = 'next' | 'prod';
/**
 * 服務的模式（MR_GM_MODE，驗收 g-gm-split-modes、b-gm-demo-service）：沒設是只正式，所以每次都明寫；both 是兩種身分並存（B5 上線後拆掉）。
 * 只示範不給帳號設定與稽核紀錄的資料夾，頁面在示範那一份的前綴 /gm-demo/（部署成自己的服務 gm-demo）。
 */
export type Mode = 'both' | 'official' | 'demo';
const WHO = Object.keys(ACCOUNTS) as Who[];

/** 服務的上限（platform/gm 的預設；GET /v1/me 的 limits）。 */
export const THRESHOLD = 1000;
export const LIMIT = 100000;

export interface Session {
  token: string;
  expires_at: string;
}
export interface Reply {
  status: number;
  data: Record<string, unknown>;
}

// 埠號 = 基準 + PORT_OFFSET + 2 × 平行編號（公開與管理各一個）。基準在 1024–32767（scripts/lib/games.sh、lessons L-1500）。
const BASE_PORT = 18500;
const portFor = (slot: number): number => {
  const p = BASE_PORT + Number(process.env['PORT_OFFSET'] ?? '0') + 2 * slot;
  if (p < 1024 || p + 1 > 32767) {
    throw new Error(`埠 ${String(p)} 不在 1024–32767：32768 以上是 Linux 的臨時埠範圍，會偶發撞埠`);
  }
  return p;
};

/** 行程已經結束：正常結束有結束碼，被訊號殺掉的只有訊號名（結束碼是 null）。 */
const exited = (p: ChildProcess): boolean => p.exitCode !== null || p.signalCode !== null;

export class Gm {
  readonly url: string;
  /** 這一份的頁面：只示範在 /gm-demo/，其餘在 /gm/。 */
  readonly home: string;
  private readonly keys = new Map<Who, string>();
  private readonly dir: string;
  private proc: ChildProcess | undefined;
  private log = '';

  constructor(
    private readonly port: number,
    private readonly stage: Stage = 'next',
    private readonly mode: Mode = 'both',
  ) {
    this.url = `http://127.0.0.1:${String(port)}`;
    this.home = this.url + (mode === 'demo' ? '/gm-demo/' : '/gm/');
    this.dir = mkdtempSync(join(tmpdir(), 'gm-e2e-'));
    const lines = ['accounts:'];
    for (const who of WHO) {
      const a = ACCOUNTS[who];
      const key = randomBytes(32).toString('base64url');
      this.keys.set(who, key);
      const sum = createHash('sha256').update(key).digest('hex');
      lines.push(
        `  - id: ${a.id}`,
        `    name: ${a.name}`,
        `    roles: [${a.role}]`,
        `    key_sha256: ${sum}`,
      );
    }
    writeFileSync(join(this.dir, 'accounts.yaml'), lines.join('\n') + '\n', { mode: 0o600 });
  }

  /** 起服務並等到 /healthz 回 200。 */
  async start(): Promise<void> {
    if (!existsSync(BINARY)) {
      throw new Error(
        '找不到 bin/gm-server：先跑 make l4-platform-gm（或 go build -o bin/gm-server ./platform/gm/cmd/server）',
      );
    }
    const env = {
      PATH: process.env['PATH'] ?? '',
      MR_STAGE: this.stage,
      MR_ADDR: `127.0.0.1:${String(this.port)}`,
      MR_ADMIN_ADDR: `127.0.0.1:${String(this.port + 1)}`,
      MR_GM_MODE: this.mode,
      ...(this.stage === 'next' && this.mode !== 'demo'
        ? { MR_GM_ACCOUNTS: join(this.dir, 'accounts.yaml') }
        : {}),
      ...(this.mode === 'demo' ? {} : { MR_STATE_DIR: this.dir }),
    };
    const proc = spawn(BINARY, [], { env, stdio: ['ignore', 'pipe', 'pipe'] });
    this.proc = proc;
    const keep = (b: { toString(): string }): void => {
      this.log = (this.log + b.toString()).slice(-200_000);
    };
    proc.stdout.on('data', keep);
    proc.stderr.on('data', keep);
    const deadline = Date.now() + 15_000;
    while (Date.now() < deadline) {
      if (exited(proc)) {
        throw new Error(
          `GM 服務起不來（結束碼 ${String(proc.exitCode)}，訊號 ${String(proc.signalCode)}）：\n${this.log}`,
        );
      }
      try {
        const r = await fetch(this.url + '/healthz');
        if (r.ok) {
          return;
        }
      } catch {
        // 還沒開始聽
      }
      await new Promise((r) => setTimeout(r, 50));
    }
    throw new Error(`GM 服務 15 秒內沒有起來：\n${this.log}`);
  }

  /** 停服務；記憶體裡的權杖、帳與示範身分的紀錄跟著消失，正式帳號的稽核紀錄與申請存在檔案裡、留著。 */
  async stop(): Promise<void> {
    const proc = this.proc;
    this.proc = undefined;
    if (proc === undefined || exited(proc)) {
      return;
    }
    const done = new Promise<void>((r) => {
      proc.once('exit', () => {
        r();
      });
    });
    proc.kill('SIGTERM');
    const timer = setTimeout(() => {
      proc.kill('SIGKILL');
    }, 5_000);
    await done;
    clearTimeout(timer);
  }

  async restart(): Promise<void> {
    await this.stop();
    await this.start();
  }

  /**
   * 造出「寫了決定、還沒寫結果，帳號就停用了」：停服務，拿掉稽核檔最後一行（那道指令的結果），把帳號標成停用，再起服務。
   * 帳是記憶體的替身，重開就歸零，所以接手之後帳上只有接手記的那一筆。
   */
  async strand(who: Who): Promise<void> {
    await this.stop();
    const audit = join(this.dir, 'audit.jsonl');
    const lines = readFileSync(audit, 'utf8').trimEnd().split('\n');
    // 最後兩行要是同一道指令的「套用中」與結果：登入也寫進這個檔，中間夾了一筆登入就會剪錯行
    const [intent, result] = lines
      .slice(-2)
      .map((l) => JSON.parse(l) as { command: string; outcome: string });
    expect(intent?.outcome, '倒數第二行是套用中的意圖').toBe('applying');
    expect(result?.command, '最後一行是那道指令的結果').toBe(intent?.command);
    writeFileSync(audit, lines.slice(0, -1).join('\n') + '\n', { mode: 0o600 });
    const accounts = join(this.dir, 'accounts.yaml');
    const id = `  - id: ${ACCOUNTS[who].id}\n`;
    const text = readFileSync(accounts, 'utf8').replace(id, id + '    disabled: true\n');
    writeFileSync(accounts, text, { mode: 0o600 });
    await this.start();
  }

  output(): string {
    return this.log;
  }

  cleanup(): void {
    rmSync(this.dir, { recursive: true, force: true });
  }

  key(who: Who): string {
    const k = this.keys.get(who);
    if (k === undefined) {
      throw new Error(`沒有 ${who} 的金鑰`);
    }
    return k;
  }

  async call(method: string, path: string, token: string, body?: unknown): Promise<Reply> {
    const headers: Record<string, string> = {};
    if (token !== '') {
      headers['Authorization'] = 'Bearer ' + token;
    }
    const init: RequestInit = { method, headers };
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(body);
    }
    const r = await fetch(this.url + '/v1/' + path, init);
    const text = await r.text();
    return {
      status: r.status,
      data: text === '' ? {} : (JSON.parse(text) as Record<string, unknown>),
    };
  }

  async login(who: Who): Promise<Session> {
    const r = await this.call('POST', 'sessions', '', {
      account: ACCOUNTS[who].id,
      key: this.key(who),
    });
    expect(r.status, `${who} 登入`).toBe(201);
    return { token: String(r.data['token']), expires_at: String(r.data['expires_at']) };
  }

  private async write(s: Session, path: string, body: Record<string, unknown>): Promise<Reply> {
    const r = await this.call('POST', path, s.token, {
      id: randomUUID().replaceAll('-', ''),
      ...body,
    });
    expect(r.status, `${path} ${JSON.stringify(r.data)}`).toBe(200);
    return r;
  }

  /** 調整積分；回 outcome（done、pending、refused）與申請編號。 */
  async adjust(
    s: Session,
    player: string,
    amount: number,
    reason: string,
    game = 'baccarat',
  ): Promise<{ outcome: string; request: string }> {
    const r = await this.write(s, 'adjust', { game, player, amount, reason });
    const request = r.data['request'];
    return {
      outcome: String(r.data['outcome']),
      request: typeof request === 'string' ? request : '',
    };
  }

  async decide(
    s: Session,
    kind: 'approve' | 'reject',
    request: string,
    note: string,
  ): Promise<string> {
    const r = await this.write(s, kind, { request, note });
    return String(r.data['outcome']);
  }

  async balance(s: Session, player: string, game = 'baccarat'): Promise<number> {
    const r = await this.call('GET', `players/${game}/${player}`, s.token);
    expect(r.status).toBe(200);
    return Number(r.data['balance']);
  }
}

/**
 * 用 API 登入，把權杖放進分頁的 sessionStorage 再打開頁面：頁面照「已登入」的路徑進工作台。
 * 權杖寫在同源、不跑主控台腳本的 /gm/healthz 上，不寫在 GM 頁面上：GM 頁面一打開就拿分頁裡的舊權杖問
 * /v1/me，收到 401 就清掉分頁裡的權杖，那一下晚於寫入時新權杖跟著被清掉（lessons L-1318）。
 */
export const openAs = async (page: Page, gm: Gm, who: Who): Promise<Session> => {
  const s = await gm.login(who);
  await page.goto(gm.url + '/gm/healthz');
  await page.evaluate((v) => {
    sessionStorage.setItem('gm.session', v);
  }, JSON.stringify(s));
  await page.goto(gm.url + '/gm/');
  await expect(page.locator('#bench')).toBeVisible();
  return s;
};

/** 帳號＋金鑰收在示範身分下面（驗收 g-gm-demo-entry D1）：打開「用帳號與金鑰登入」才填得到。 */
export const openForm = async (page: Page): Promise<void> => {
  await page.click('#signin-more summary');
  await expect(page.locator('#account')).toBeVisible();
};

/** 在玩家查詢填玩家編號送出，等玩家卡片出來。 */
export const findPlayer = async (page: Page, player: string): Promise<void> => {
  await page.fill('#player-id', player);
  await page.click('#search button[type="submit"]');
  await expect(page.locator('#p-id')).toHaveText(player);
};

/** 等頁面上有盡頭的動畫（抽屜滑入、淡入）都跑完再量位置；無限循環的不等。 */
export const settled = (page: Page): Promise<void> =>
  page.evaluate(async () => {
    const finite = document
      .getAnimations()
      .filter((a) => a.effect?.getComputedTiming().endTime !== Infinity);
    await Promise.all(finite.map((a) => a.finished));
  });

/** 三種尺寸（驗收條件 g-gm-console-ops O10）：手機直、手機橫、桌機。 */
export const SIZES = [
  { name: '390x844', width: 390, height: 844 },
  { name: '844x390', width: 844, height: 390 },
  { name: '1280x800', width: 1280, height: 800 },
] as const;

export const test = base.extend<{ stage: Stage; mode: Mode; gm: Gm }>({
  stage: ['next', { option: true }],
  mode: ['both', { option: true }],
  gm: async ({ page, stage, mode }, use, testInfo) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    const gm = new Gm(portFor(testInfo.parallelIndex), stage, mode);
    try {
      await gm.start();
      await use(gm);
    } finally {
      // 先拆掉測試攔下的請求再關服務（L-1321）：頁面的定時更新可能正卡在攔截裡（route.fetch 轉給服務），
      // 服務先關掉的話那一次轉送連不上，例外算到已經跑完的測試頭上。拆掉之後還在跑的那幾個丟的錯一律吞掉，它們已經不屬於任何斷言。
      await page.unrouteAll({ behavior: 'ignoreErrors' });
      await gm.stop();
      if (testInfo.status !== testInfo.expectedStatus) {
        await testInfo.attach('gm-server.log', { body: gm.output(), contentType: 'text/plain' });
      }
      gm.cleanup();
    }
    expect(errors, '頁面腳本不該丟出例外').toEqual([]);
  },
});
export { expect };
