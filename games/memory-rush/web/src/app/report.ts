// 錯誤回報（frontend §9）：onerror、unhandledrejection、WebGL context lost 一律進這裡。
// 去重、每分鐘最多 5 筆，只記在本地並計數、不送出：v1 不開 POST /v1/client-errors（frontend §9，2026-12-05 決定）。
import { log } from './log';

export interface ErrorRecord {
  readonly build: string;
  readonly tick: number;
  readonly seat: number;
  readonly message: string;
  readonly stack: string;
}

const PER_MINUTE = 5;

export class ErrorReporter {
  count = 0;
  readonly recent: ErrorRecord[] = [];
  private readonly seen = new Set<string>();
  private windowStart = 0;
  private windowCount = 0;

  constructor(
    private readonly build: string,
    private readonly context: () => { tick: number; seat: number },
    private readonly now: () => number,
  ) {}

  install(target: Window, canvas: HTMLCanvasElement | null): void {
    target.addEventListener('error', (e) => {
      this.report(e.message, e.error instanceof Error ? (e.error.stack ?? '') : '');
    });
    target.addEventListener('unhandledrejection', (e) => {
      const r: unknown = e.reason;
      this.report(
        r instanceof Error ? r.message : String(r),
        r instanceof Error ? (r.stack ?? '') : '',
      );
    });
    canvas?.addEventListener('webglcontextlost', () => {
      this.report('WebGL context lost', '');
    });
  }

  report(message: string, stack: string): void {
    this.count++;
    const key = `${message}\n${stack.split('\n', 2).join('\n')}`;
    if (this.seen.has(key)) return;
    this.seen.add(key);
    const t = this.now();
    if (t - this.windowStart > 60_000) {
      this.windowStart = t;
      this.windowCount = 0;
    }
    if (this.windowCount >= PER_MINUTE) return;
    this.windowCount++;
    const ctx = this.context();
    const rec: ErrorRecord = { build: this.build, tick: ctx.tick, seat: ctx.seat, message, stack };
    this.recent.push(rec);
    if (this.recent.length > 20) this.recent.shift();
    log.error(message, stack);
  }
}
