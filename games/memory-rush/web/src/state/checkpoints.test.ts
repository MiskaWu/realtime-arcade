// 快照點的帳（netcode §12、lessons L-902）：測試建置記下整局每個快照點怎麼來的，
// 對帳時每一點都要有交代：比過、或落在一次重連的斷線區間裡；兩者都不是就是漏了。
import { describe, expect, it } from 'vitest';
import {
  CheckpointLog,
  auditCheckpoints,
  serverConflicts,
  type CheckpointView,
} from './checkpoints';

const EVERY = 20;

/** 從 tick 20 起每 20 tick 一份快照，本機雜湊與伺服器相同，直到 last（含）。 */
function play(log: CheckpointLog, from: number, last: number): void {
  for (let t = from; t <= last; t += EVERY) log.snapshot(t, `h${String(t)}`, `h${String(t)}`);
}

describe('CheckpointLog 與 auditCheckpoints', () => {
  it('整局沒有斷線：每一點都比過', () => {
    const log = new CheckpointLog();
    log.snapshot(0, null, 'h0');
    play(log, EVERY, 200);
    const a = auditCheckpoints(log.view(), 200, EVERY);
    expect(a).toEqual({ compared: 10, excused: [], missing: [], mismatched: [] });
  });

  it('重連：斷線到補上快照之間的點算有交代，補上的那份不算比過', () => {
    const log = new CheckpointLog();
    log.snapshot(0, null, 'h0');
    play(log, EVERY, 80);
    log.drop(93);
    log.drop(95); // 重連途中又報一次：以第一次為準
    log.snapshot(137, null, 'h137');
    play(log, 140, 200);
    const v = log.view();
    expect(v.gaps).toEqual([{ from: 93, to: 137 }]);
    const a = auditCheckpoints(v, 200, EVERY);
    expect(a.missing).toEqual([]);
    expect(a.mismatched).toEqual([]);
    expect(a.excused).toEqual([100, 120]);
    expect(a.compared).toBe(8);
  });

  it('補上的快照剛好落在快照點：那一點算有交代', () => {
    const log = new CheckpointLog();
    play(log, EVERY, 60);
    log.drop(61);
    log.snapshot(100, null, 'h100');
    play(log, 120, 140);
    const a = auditCheckpoints(log.view(), 140, EVERY);
    expect(a.excused).toEqual([80, 100]);
    expect(a.missing).toEqual([]);
    expect(a.compared).toBe(5);
  });

  it('斷線剛好落在第 t tick 的 Frame 之後、快照之前：t 算有交代', () => {
    // 伺服器先送第 t tick 的 Frame、再送快照；Frame 套用後鏡像已在 t，斷線時記下 from = t，這一份快照沒有收到。
    const log = new CheckpointLog();
    play(log, EVERY, 60);
    log.drop(80);
    log.snapshot(117, null, 'h117');
    play(log, 120, 140);
    const a = auditCheckpoints(log.view(), 140, EVERY);
    expect(a.missing).toEqual([]);
    expect(a.excused).toEqual([80, 100]);
    expect(a.compared).toBe(5);
  });

  it('第 t tick 的快照收到之後才斷線：t 照樣比過，不算進斷線區間', () => {
    const log = new CheckpointLog();
    play(log, EVERY, 80);
    log.drop(80);
    log.snapshot(117, null, 'h117');
    play(log, 120, 140);
    const a = auditCheckpoints(log.view(), 140, EVERY);
    expect(a.missing).toEqual([]);
    expect(a.excused).toEqual([100]);
    expect(a.compared).toBe(6);
  });

  it('沒有斷線卻少了點：列為漏掉', () => {
    const log = new CheckpointLog();
    play(log, EVERY, 60);
    play(log, 100, 120);
    const a = auditCheckpoints(log.view(), 140, EVERY);
    expect(a.missing).toEqual([80, 140]);
    expect(a.excused).toEqual([]);
  });

  it('什麼都沒記（例如鉤子壞了）：每一點都漏掉，不會默默通過', () => {
    const a = auditCheckpoints(new CheckpointLog().view(), 100, EVERY);
    expect(a.compared).toBe(0);
    expect(a.missing).toEqual([20, 40, 60, 80, 100]);
  });

  it('還在斷線中就結束：斷線之後的點都沒有交代', () => {
    const log = new CheckpointLog();
    play(log, EVERY, 40);
    log.drop(41);
    const a = auditCheckpoints(log.view(), 80, EVERY);
    expect(a.missing).toEqual([60, 80]);
  });

  it('本機與伺服器不同：列為不一致', () => {
    const log = new CheckpointLog();
    log.snapshot(20, 'aa', 'aa');
    log.snapshot(40, 'bb', 'cc');
    const a = auditCheckpoints(log.view(), 40, EVERY);
    expect(a.mismatched).toEqual([{ tick: 40, local: 'bb', server: 'cc' }]);
    expect(a.compared).toBe(1);
  });

  it('view 是複本：改它不影響紀錄；clear 清掉整局', () => {
    const log = new CheckpointLog();
    play(log, EVERY, 40);
    log.drop(41);
    const v = log.view();
    v.points.length = 0;
    expect(log.view().points).toHaveLength(2);
    log.clear();
    expect(log.view()).toEqual({ points: [], gaps: [] });
    log.snapshot(60, null, 'h60');
    expect(log.view().gaps).toEqual([]);
  });
});

describe('serverConflicts：各頁收到的伺服器雜湊互相對照', () => {
  const view = (points: [number, string][]): CheckpointView => ({
    points: points.map(([tick, server]) => ({ tick, local: null, server })),
    gaps: [],
  });

  it('同一 tick 各頁相同：沒有衝突；只有一頁有的 tick 不比', () => {
    expect(
      serverConflicts([
        view([
          [20, 'a'],
          [33, 'r'],
        ]),
        view([
          [20, 'a'],
          [40, 'b'],
        ]),
      ]),
    ).toEqual([]);
  });

  it('tick 0 有開局前（加入時）與開局後兩種狀態：不比', () => {
    // 加入時收到開局前的狀態，開局那一刻在同一個 tick 0 又廣播開局後的狀態（room.begin）
    const early = view([
      [0, 'lobby1'],
      [0, 'begun'],
      [20, 'a'],
    ]);
    const late = view([
      [0, 'lobby2'],
      [0, 'begun'],
      [20, 'a'],
    ]);
    expect(serverConflicts([early, late])).toEqual([]);
  });

  it('tick 0 之後同一 tick 不同：列出那一 tick 與各頁看到的值', () => {
    expect(serverConflicts([view([[20, 'a']]), view([[20, 'b']]), view([[20, 'a']])])).toEqual([
      { tick: 20, servers: ['a', 'b', 'a'] },
    ]);
  });

  it('同一頁同一 tick 前後兩份不同也算衝突', () => {
    expect(
      serverConflicts([
        view([
          [40, 'x'],
          [40, 'y'],
        ]),
      ]),
    ).toEqual([{ tick: 40, servers: ['x', 'y'] }]);
  });
});
