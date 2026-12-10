// 測試鉤子只有一份清單：netcode §12 的表要和 MrTestHook 介面逐項相同，predictions() 的欄位也是。
// 2026-12-10 審查抓到程式多了 checkpoints()、triggerIdle() 與 pressedAt，表沒跟上；改成機器比對，之後漏改就紅。
import { describe, expect, it } from 'vitest';
import netcode from '../../../docs/spec/netcode.md?raw';
import hookSrc from './test-hook.ts?raw';

/** netcode §12 的表格（到下一節為止）。 */
function section(): string {
  const sec = /\n## 12\. 測試鉤子\n([\s\S]*?)\n## 13\./.exec(netcode)?.[1];
  if (sec === undefined) throw new Error('netcode.md 找不到 §12「測試鉤子」');
  return sec;
}

/** 表格第一欄寫出的成員名（`name(...)`），一格可以有好幾個。 */
function specMembers(): string[] {
  const names: string[] = [];
  for (const line of section().split('\n')) {
    if (!line.startsWith('| `')) continue;
    for (const m of (line.split('|')[1] ?? '').matchAll(/`([A-Za-z]+)\(/g)) {
      if (m[1] !== undefined) names.push(m[1]);
    }
  }
  return names.sort();
}

/** MrTestHook 介面本體。 */
function hookBody(): string {
  const body = /export interface MrTestHook \{\n([\s\S]*?)\n\}/.exec(hookSrc)?.[1];
  if (body === undefined) throw new Error('test-hook.ts 找不到 MrTestHook');
  return body;
}

describe('測試鉤子與 netcode §12', () => {
  it('成員一一對應', () => {
    const inCode = [...hookBody().matchAll(/^ {2}([A-Za-z]+)\(/gm)].map((m) => m[1] ?? '').sort();
    expect(inCode.length).toBeGreaterThan(20);
    expect(specMembers()).toEqual(inCode);
  });

  it('predictions() 的欄位一一對應', () => {
    const block = /^ {2}predictions\(\): \{\n([\s\S]*?)\n {2}\}\[\];/m.exec(hookBody())?.[1];
    if (block === undefined) throw new Error('MrTestHook 找不到 predictions() 的欄位');
    const inCode = [...block.matchAll(/^ {4}([A-Za-z]+):/gm)].map((m) => m[1] ?? '').sort();
    const row = section()
      .split('\n')
      .find((l) => l.startsWith('| `predictions()`'));
    const fields = /`\{([^}]*)\}`/.exec(row ?? '')?.[1];
    if (fields === undefined) throw new Error('§12 的 predictions() 那一列沒有寫欄位');
    expect(
      fields
        .split(',')
        .map((f) => f.trim())
        .sort(),
    ).toEqual(inCode);
  });
});
