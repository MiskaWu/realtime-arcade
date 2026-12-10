// 快照點的帳（netcode §12，只在測試建置記錄；lessons L-902）。
// 整局每一份快照記下：本機在那一刻自己算出的雜湊、快照帶來的伺服器雜湊；連線或重連後整個載入的那一份沒有本機雜湊。
// 對局中斷線到補上快照之間沒有收到任何快照，記成一段斷線區間。
// L4 在一局結束後一次讀回、逐點對帳，不必在對局中從外面輪詢保留窗：測試的步調與頁面、伺服器的步調脫鉤時也不會漏點。
// 純資料：不碰 DOM、PixiJS 或時間來源；e2e 直接 import auditCheckpoints（本檔不得載入 JSON 資料）。

export interface Checkpoint {
  readonly tick: number;
  /** 本機在這份快照到達時自己算出的雜湊；整個載入的那一份（連線、重連後第一份）為 null。 */
  readonly local: string | null;
  /** 快照帶來的伺服器雜湊。 */
  readonly server: string;
}

/**
 * 一段斷線：from 是斷線時鏡像的 tick，to 是補上的那份快照的 tick。from（含）到 to（不含）之間沒有收到的快照點都算有交代：
 * 伺服器先送第 t tick 的 Frame、再送快照，斷線落在兩者之間時鏡像已在 t，那一份快照卻沒到。收到了的照樣比。
 */
export interface Gap {
  readonly from: number;
  readonly to: number;
}

export interface CheckpointView {
  points: Checkpoint[];
  gaps: Gap[];
}

export class CheckpointLog {
  private readonly points: Checkpoint[] = [];
  private readonly gaps: Gap[] = [];
  private dropAt: number | null = null;

  /** 連線掉了（開始重連）：記下斷線時鏡像的 tick。重連途中再報不覆寫，以第一次為準。 */
  drop(tick: number): void {
    this.dropAt ??= tick;
  }

  /** 收到一份快照。local 為 null 表示整個載入；若之前斷過線，這份快照結束那段斷線區間。 */
  snapshot(tick: number, local: string | null, server: string): void {
    if (local === null && this.dropAt !== null) {
      this.gaps.push({ from: this.dropAt, to: tick });
      this.dropAt = null;
    }
    this.points.push({ tick, local, server });
  }

  view(): CheckpointView {
    return { points: this.points.map((p) => ({ ...p })), gaps: this.gaps.map((g) => ({ ...g })) };
  }

  clear(): void {
    this.points.length = 0;
    this.gaps.length = 0;
    this.dropAt = null;
  }
}

export interface CheckpointAudit {
  /** 本機自己算過、和伺服器一致的快照點數。 */
  compared: number;
  /** 有交代、但沒有比的快照點：落在斷線區間裡，或是補上的那一份（整個載入）。 */
  excused: number[];
  /** 沒有交代的快照點：沒收到，也不在任何斷線區間裡。 */
  missing: number[];
  mismatched: { tick: number; local: string; server: string }[];
}

/** 逐一檢查 every、2·every … lastTick 每個快照點；同一 tick 有多筆時以最後一筆為準。 */
export function auditCheckpoints(
  v: CheckpointView,
  lastTick: number,
  every: number,
): CheckpointAudit {
  const at = new Map<number, Checkpoint>();
  for (const p of v.points) at.set(p.tick, p);
  const out: CheckpointAudit = { compared: 0, excused: [], missing: [], mismatched: [] };
  for (let t = every; t <= lastTick; t += every) {
    const p = at.get(t);
    if (p === undefined) {
      if (v.gaps.some((g) => g.from <= t && t < g.to)) out.excused.push(t);
      else out.missing.push(t);
    } else if (p.local === null) {
      out.excused.push(t);
    } else if (p.local === p.server) {
      out.compared++;
    } else {
      out.mismatched.push({ tick: t, local: p.local, server: p.server });
    }
  }
  return out;
}

export interface ServerConflict {
  tick: number;
  /** 依頁、依收到順序排列的伺服器雜湊。 */
  servers: string[];
}

/**
 * 各頁收到的同一 tick 伺服器雜湊必須相同：tick 0 之後，狀態只在 tick 之間推進，同一 tick 只有一個狀態。
 * tick 0 不比：加入時拿到的是開局前的狀態（隨入座的人數而變），開局那一刻又在同一個 tick 0 廣播開局後的狀態。
 */
export function serverConflicts(views: readonly CheckpointView[]): ServerConflict[] {
  const seen = new Map<number, string[]>();
  for (const v of views) {
    for (const p of v.points) {
      if (p.tick === 0) continue;
      const list = seen.get(p.tick);
      if (list === undefined) seen.set(p.tick, [p.server]);
      else list.push(p.server);
    }
  }
  const out: ServerConflict[] = [];
  for (const [tick, servers] of seen) {
    if (servers.some((s) => s !== servers[0])) out.push({ tick, servers });
  }
  return out.sort((a, b) => a.tick - b.tick);
}
