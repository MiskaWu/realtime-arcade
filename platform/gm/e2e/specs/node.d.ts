// 這個套件用到的 Node 功能，只宣告用到的部分；簽名照 Node 24 的文件。
// 不裝 @types/node：pnpm 會把它提升到整個工作區，Playwright 型別裡的 `/// <reference types="node" />` 就解析得到，
// games/*/web 與 tools/* 刻意不含 Node 型別（tsconfig 的 types: []）的型別檢查會被帶進 Node 的全域型別
// （setTimeout 回傳 Timeout、Buffer），前端程式誤用 Node 功能也不會被擋。
// 同一個做法見 games/memory-rush/web/playwright.config.ts 自己宣告的 process。

declare const process: { readonly env: Readonly<Record<string, string | undefined>> };

declare module 'node:child_process' {
  interface Output {
    /** 收到的是 Buffer；這裡只用 toString()。 */
    on(event: 'data', listener: (chunk: { toString(): string }) => void): this;
  }
  export interface ChildProcess {
    readonly stdout: Output;
    readonly stderr: Output;
    /** 正常結束才有結束碼；被訊號殺掉的是 null，看 signalCode。 */
    readonly exitCode: number | null;
    readonly signalCode: string | null;
    once(event: 'exit', listener: () => void): this;
    kill(signal: 'SIGTERM' | 'SIGKILL'): boolean;
  }
  export function spawn(
    command: string,
    args: readonly string[],
    options: { env: Readonly<Record<string, string>>; stdio: readonly ['ignore', 'pipe', 'pipe'] },
  ): ChildProcess;
}

declare module 'node:crypto' {
  export function randomBytes(size: number): { toString(encoding: 'base64url' | 'hex'): string };
  export function createHash(algorithm: 'sha256'): {
    update(data: string): { digest(encoding: 'hex'): string };
  };
  export function randomUUID(): string;
}

declare module 'node:fs' {
  export function readFileSync(path: URL | string, encoding: 'utf8'): string;
  export function existsSync(path: string): boolean;
  export function mkdtempSync(prefix: string): string;
  export function rmSync(path: string, options: { recursive: boolean; force: boolean }): void;
  export function writeFileSync(path: string, data: string, options: { mode: number }): void;
}

declare module 'node:os' {
  export function tmpdir(): string;
}

declare module 'node:path' {
  export function join(...paths: string[]): string;
}

declare module 'node:url' {
  export function fileURLToPath(url: URL): string;
}
