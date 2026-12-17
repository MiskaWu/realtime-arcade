// 權威鏡像（netcode §5、§8）：依 Frame.events 的順序套用伺服器事件，與 Go sim 的公開狀態逐欄相同。
// 另外維護兩份顯示用資料：保留 despawnTick 的實體清單（延遲時間軸要畫到事件 tick 為止）與待播特效。
import type { FrameMsg, GameEvent, SnapshotMsg } from '../shared/domain';
import {
  BULLET_LIFETIME,
  FIRE_COOLDOWN,
  FP,
  NUM_KINDS,
  ROUND_TICKS,
  isKind,
  kindSpec,
} from '../shared/rules';
import { coinWindow, coinsArrived, killTier } from './celebrate';
import type { KillTier } from './celebrate';
import { FxRing, FxType } from './fx';
import { stateHash } from './hash';
import { newMirrorState, newSeat } from './model';
import type { BulletState, MirrorState, TargetState } from './model';
import { RoundLog } from './round-log';

/** 顯示中的目標；被擊殺或離場後仍保留到 despawnTick。 */
export interface DisplayTarget {
  id: number;
  kind: number;
  pathId: number;
  spawnTick: number;
  despawnTick: number;
  /** 最近一次被命中（未擊殺）的顯示 tick；沒有為 −1。 */
  hitTick: number;
}

export interface DisplayBullet {
  id: number;
  seat: number;
  bet: number;
  angle: number;
  fireTick: number;
  clientSeq: number;
  despawnTick: number;
}

export interface NewsInfo {
  readonly tick: number;
  readonly news: number;
  readonly kind: number;
  readonly magnitude: number;
}

export interface DesyncInfo {
  readonly tick: number;
  readonly local: string;
  readonly remote: string;
}

/** 命中在 [T−1, T] 之間發生；顯示上取區間中點。 */
const HIT_DISPLAY_OFFSET = 0.5;

/**
 * 一筆籌碼或庫存的變動，記在畫面上演出它的時刻：開火是子彈出現、退還是子彈消失、派彩是金幣飛到名牌
 * （art-direction §6.1：一枚到一份，tick 是第一枚、end 是最後一枚；入庫跟第一枚）。
 */
interface SeatChange {
  readonly tick: number;
  /** 最後一份演到的時刻；只有一份時等於 tick。 */
  readonly end: number;
  /** 派彩的金幣：擊殺特效的時刻與分級。null 表示一次到齊。 */
  readonly coin: { readonly t0: number; readonly tier: KillTier } | null;
  readonly seat: number;
  readonly chips: number;
  /** 入庫的零件種類（1–5）；0 表示這筆不動庫存。 */
  readonly kind: number;
  readonly units: number;
  /** 開火扣款。自己的開火在按下時已由預測扣掉（netcode §6），不跟著時間線延後。 */
  readonly fire: boolean;
}

export class Mirror {
  state: MirrorState = newMirrorState();
  readonly displayTargets: DisplayTarget[] = [];
  readonly displayBullets: DisplayBullet[] = [];
  readonly fx = new FxRing();
  readonly log = new RoundLog();
  lastNews: NewsInfo | null = null;
  desyncCount = 0;
  lastDesync: DesyncInfo | null = null;
  /** 收到的 Frame 比鏡像舊（丟棄）、跳號、事件對不上的次數。 */
  staleFrames = 0;
  frameGaps = 0;
  inconsistencies = 0;
  /** 畫面還可能沒演到的籌碼與庫存變動，依套用順序；pruneDisplay 裁掉已演過的。 */
  private readonly changes: SeatChange[] = [];

  /** 新的一局：清空一切。 */
  reset(): void {
    this.state = newMirrorState();
    this.displayTargets.length = 0;
    this.displayBullets.length = 0;
    this.changes.length = 0;
    this.log.clear();
    this.lastNews = null;
    this.desyncCount = 0;
    this.lastDesync = null;
    this.staleFrames = 0;
    this.frameGaps = 0;
    this.inconsistencies = 0;
  }

  /** 套用一則 Frame。tick 0 在開局前可能重複出現（階段切換），其餘必須是 tick + 1。 */
  applyFrame(frame: FrameMsg): void {
    const s = this.state;
    if (frame.tick < s.tick) {
      this.staleFrames++;
      return;
    }
    if (frame.tick > s.tick + 1) this.frameGaps++;
    for (const ev of frame.events) this.applyEvent(frame.tick, ev);
    s.tick = frame.tick;
    for (let k = 0; k < NUM_KINDS; k++) s.prices[k] = frame.prices[k] ?? s.prices[k] ?? 0;
    this.expireTargets(frame.tick);
    this.log.recordPrices(frame.tick, s.prices);
    if (frame.tick <= ROUND_TICKS) this.log.haveEvents[frame.tick] = 1;
  }

  /** 自己的開火被拒：伺服器的 last_client_seq 仍會前進（netcode §2 第 1 步）。 */
  applyOwnReject(seat: number, clientSeq: number): void {
    const p = this.state.seats[seat];
    if (p !== undefined && clientSeq > p.lastClientSeq) p.lastClientSeq = clientSeq;
  }

  /**
   * 收到每 20 tick 的快照：比對雜湊，不同就以快照整個取代鏡像（netcode §8）。
   * 回傳是否一致。tick 對不上也視為不一致。
   */
  reconcile(snap: SnapshotMsg): boolean {
    const local = this.state.tick === snap.tick ? stateHash(this.state) : '';
    if (local === snap.stateHash) return true;
    this.desyncCount++;
    this.lastDesync = { tick: snap.tick, local, remote: snap.stateHash };
    this.loadSnapshot(snap);
    return false;
  }

  /** 以快照整個取代鏡像（連線、重連、去同步）。特效不補播。 */
  loadSnapshot(snap: SnapshotMsg): void {
    const s = newMirrorState();
    s.tick = snap.tick;
    s.phase = snap.phase;
    for (const p of snap.players) {
      const seat = s.seats[p.seat] ?? newSeat();
      seat.chips = p.chips;
      seat.wagered = p.wagered;
      seat.paidOut = p.paidOut;
      for (let k = 0; k < NUM_KINDS; k++) seat.inventory[k] = p.inventory[k] ?? 0;
      seat.lastClientSeq = p.lastClientSeq;
      seat.nextFireTick = p.nextFireTick;
      seat.isBot = p.isBot;
      seat.connected = p.connected;
      seat.displayName = p.displayName;
    }
    for (const t of snap.targets) {
      s.targets.push({ id: t.id, kind: t.kind, pathId: t.pathId, spawnTick: t.spawnTick });
      this.log.targetKinds.set(t.id, t.kind);
    }
    s.targets.sort(byId);
    for (const b of snap.bullets) {
      s.bullets.push({
        id: b.id,
        seat: b.seat,
        bet: b.bet,
        angle: b.angle,
        fireTick: b.fireTick,
        clientSeq: b.clientSeq,
      });
      this.log.bulletInfo.set(b.id, [b.seat, b.bet]);
    }
    s.bullets.sort(byId);
    for (let k = 0; k < NUM_KINDS; k++) s.prices[k] = snap.prices[k] ?? 0;
    s.nextTargetId = snap.nextTargetId;
    s.nextBulletId = snap.nextBulletId;
    this.state = s;
    this.log.recordPrices(snap.tick, s.prices);

    this.displayTargets.length = 0;
    for (const t of s.targets) this.displayTargets.push(displayTarget(t));
    this.displayBullets.length = 0;
    for (const b of s.bullets) this.displayBullets.push(displayBullet(b));
    this.fx.next += this.fx.capacity; // 舊特效全部作廢
    this.changes.length = 0; // 數字從快照的值開始，和特效一樣不補演
  }

  /**
   * 座位在畫面時刻 rt 的籌碼：權威值減去畫面還沒演到（時刻 > rt）的變動，再減去還沒確認的押注。
   * HUD 的籌碼與分數、名牌一律讀這個，數字和特效走同一條時間線，不會比擊殺特效先跳。
   * mySeat 的開火扣款不延後：按下時已由預測扣掉（pendingBets），確認後不能先加回來再扣一次。
   * 最少是 0：還在飛的派彩、還沒演到的退還已經進帳、可以花，花掉之後畫面上的錢會不夠扣。
   * 這時停在 0，等金幣到了補滿花掉的再往上加。下限只夾在這裡，扣完所有東西之後夾一次。
   */
  chipsAt(seat: number, rt: number, mySeat: number, pendingBets = 0): number {
    let v = this.state.seats[seat]?.chips ?? 0;
    for (const c of this.changes) {
      if (c.seat !== seat || c.end <= rt || (c.fire && seat === mySeat)) continue;
      v -= c.chips - shownPart(c, rt);
    }
    return Math.max(0, v - pendingBets);
  }

  /** 座位在畫面時刻 rt 的庫存（單位數），寫進長度 5 的 out。 */
  inventoryAt(seat: number, rt: number, out: number[]): void {
    const inv = this.state.seats[seat]?.inventory;
    for (let k = 0; k < NUM_KINDS; k++) out[k] = inv?.[k] ?? 0;
    for (const c of this.changes) {
      if (c.seat !== seat || c.tick <= rt || c.kind === 0) continue;
      out[c.kind - 1] = (out[c.kind - 1] ?? 0) - c.units;
    }
  }

  /** 丟掉在 beforeTick 之前就已消失的顯示紀錄（原地壓縮，不配置）。 */
  pruneDisplay(beforeTick: number): void {
    let w = 0;
    const ts = this.displayTargets;
    for (const t of ts) {
      if (t.despawnTick > beforeTick) ts[w++] = t;
    }
    ts.length = w;
    w = 0;
    const bs = this.displayBullets;
    for (const b of bs) {
      if (b.despawnTick > beforeTick) bs[w++] = b;
    }
    bs.length = w;
    w = 0;
    const cs = this.changes;
    for (const c of cs) {
      if (c.end > beforeTick) cs[w++] = c;
    }
    cs.length = w;
  }

  hash(): string {
    return stateHash(this.state);
  }

  private applyEvent(tick: number, ev: GameEvent): void {
    const s = this.state;
    switch (ev.type) {
      case 'bulletFired': {
        const seat = s.seats[ev.seat];
        if (seat === undefined) {
          this.inconsistencies++;
          return;
        }
        seat.chips -= ev.bet;
        this.changes.push({
          tick: ev.fireTick,
          end: ev.fireTick,
          coin: null,
          seat: ev.seat,
          chips: -ev.bet,
          kind: 0,
          units: 0,
          fire: true,
        });
        seat.nextFireTick = ev.fireTick + FIRE_COOLDOWN;
        if (ev.clientSeq > seat.lastClientSeq) seat.lastClientSeq = ev.clientSeq;
        const b: BulletState = {
          id: ev.bulletId,
          seat: ev.seat,
          bet: ev.bet,
          angle: ev.angle,
          fireTick: ev.fireTick,
          clientSeq: ev.clientSeq,
        };
        s.bullets.push(b);
        s.nextBulletId = ev.bulletId + 1;
        this.displayBullets.push(displayBullet(b));
        this.log.bulletInfo.set(b.id, [b.seat, b.bet]);
        return;
      }
      case 'spawned': {
        const t: TargetState = {
          id: ev.targetId,
          kind: ev.kind,
          pathId: ev.pathId,
          spawnTick: ev.spawnTick,
        };
        s.targets.push(t);
        s.nextTargetId = ev.targetId + 1;
        this.displayTargets.push(displayTarget(t));
        this.log.spawns.push({
          targetId: t.id,
          tick: t.spawnTick,
          kind: t.kind,
          pathId: t.pathId,
        });
        this.log.targetKinds.set(t.id, t.kind);
        return;
      }
      case 'hit':
        this.applyHit(tick, ev.bulletId, ev.targetId, ev.x, ev.y, ev.killed, ev.payout, ev.fake);
        return;
      case 'bulletExpired': {
        const i = indexById(s.bullets, ev.bulletId);
        const b = s.bullets[i];
        if (b === undefined) {
          this.inconsistencies++;
          return;
        }
        s.bullets.splice(i, 1);
        const seat = s.seats[b.seat];
        if (seat !== undefined) {
          seat.chips += b.bet;
          this.changes.push({
            tick,
            end: tick,
            coin: null,
            seat: b.seat,
            chips: b.bet,
            kind: 0,
            units: 0,
            fire: false,
          });
        }
        this.setBulletDespawn(b.id, tick);
        return;
      }
      case 'marketNews':
        this.lastNews = { tick, news: ev.news, kind: ev.kind, magnitude: ev.magnitudeBp };
        this.log.news.push({ tick, news: ev.news, kind: ev.kind, magnitude: ev.magnitudeBp });
        this.fx.push(tick, FxType.News, 0, 0, -1, ev.kind, ev.magnitudeBp);
        return;
      case 'phaseChanged':
        s.phase = ev.phase;
        return;
      case 'playerPresence': {
        // 不屬於模擬狀態（不進雜湊）：只更新連線顯示。
        const seat = s.seats[ev.seat];
        if (seat !== undefined) seat.connected = ev.connected;
        return;
      }
    }
  }

  private applyHit(
    tick: number,
    bulletId: number,
    targetId: number,
    x: number,
    y: number,
    killed: boolean,
    payout: number,
    fake: boolean,
  ): void {
    const s = this.state;
    const bi = indexById(s.bullets, bulletId);
    const b = s.bullets[bi];
    const ti = indexById(s.targets, targetId);
    const t = s.targets[ti];
    if (b === undefined || t === undefined) this.inconsistencies++;
    const kind = t?.kind ?? this.log.targetKinds.get(targetId) ?? 0;
    const info = this.log.bulletInfo.get(bulletId);
    const seatNo = b?.seat ?? info?.[0] ?? -1;
    const bet = b?.bet ?? info?.[1] ?? 0;
    if (b !== undefined) s.bullets.splice(bi, 1);
    const at = tick - HIT_DISPLAY_OFFSET;
    const seat = s.seats[seatNo];
    if (seat !== undefined) {
      seat.wagered += bet;
      if (killed && !fake) {
        seat.chips += payout;
        seat.paidOut += payout;
        if (isKind(kind)) seat.inventory[kind - 1] = (seat.inventory[kind - 1] ?? 0) + bet;
        // 擊殺特效在 at（下面的 fx.push）；名牌在金幣飛到時才加，分級只看倍率（art-direction §6.1）
        const k = isKind(kind) ? kind : 0;
        const tier = killTier(k === 0 ? 0 : kindSpec(k).multiplier);
        const w = coinWindow(at, tier);
        this.changes.push({
          tick: w.first,
          end: w.last,
          coin: { t0: at, tier },
          seat: seatNo,
          chips: payout,
          kind: k,
          units: k === 0 ? 0 : bet,
          fire: false,
        });
      }
    }
    if (killed && t !== undefined) s.targets.splice(ti, 1);

    this.setBulletDespawn(bulletId, at);
    const dt = findById(this.displayTargets, targetId);
    if (dt !== undefined) {
      if (killed) dt.despawnTick = Math.min(dt.despawnTick, at);
      else dt.hitTick = at;
    }
    const px = x / FP;
    const py = y / FP;
    if (!killed) this.fx.push(at, FxType.Hit, px, py, seatNo, kind, 0);
    else if (fake) this.fx.push(at, FxType.FakeReveal, px, py, seatNo, kind, 0);
    else this.fx.push(at, FxType.Kill, px, py, seatNo, kind, payout);

    this.log.hits.push({ tick, bulletId, targetId, kind, seat: seatNo, bet, killed, fake, payout });
  }

  /** netcode §2 第 4 步：年齡達路徑時長的目標靜默移除（原地壓縮）。 */
  private expireTargets(tick: number): void {
    const ts = this.state.targets;
    let w = 0;
    for (const t of ts) {
      if (tick - t.spawnTick < kindSpec(t.kind).pathTicks) ts[w++] = t;
    }
    ts.length = w;
  }

  private setBulletDespawn(id: number, at: number): void {
    const db = findById(this.displayBullets, id);
    if (db !== undefined) db.despawnTick = Math.min(db.despawnTick, at);
  }
}

function byId(a: { id: number }, b: { id: number }): number {
  return a.id - b.id;
}

function indexById(arr: readonly { id: number }[], id: number): number {
  let lo = 0;
  let hi = arr.length - 1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    const v = arr[mid]?.id ?? 0;
    if (v === id) return mid;
    if (v < id) lo = mid + 1;
    else hi = mid - 1;
  }
  return -1;
}

function findById<T extends { id: number }>(arr: readonly T[], id: number): T | undefined {
  for (let i = arr.length - 1; i >= 0; i--) {
    const v = arr[i];
    if (v?.id === id) return v;
  }
  return undefined;
}

function displayTarget(t: TargetState): DisplayTarget {
  return {
    id: t.id,
    kind: t.kind,
    pathId: t.pathId,
    spawnTick: t.spawnTick,
    despawnTick: t.spawnTick + (isKind(t.kind) ? kindSpec(t.kind).pathTicks : 0),
    hitTick: -1,
  };
}

function displayBullet(b: BulletState): DisplayBullet {
  return {
    id: b.id,
    seat: b.seat,
    bet: b.bet,
    angle: b.angle,
    fireTick: b.fireTick,
    clientSeq: b.clientSeq,
    despawnTick: b.fireTick + BULLET_LIFETIME,
  };
}

/** 這筆變動在畫面時刻 rt 已經演到的部分（rt 在 tick 之前是 0；派彩照已到的金幣枚數，向零截斷）。 */
function shownPart(c: SeatChange, rt: number): number {
  if (c.tick > rt) return 0;
  if (c.coin === null) return c.chips;
  const n = coinsArrived(c.coin.t0, c.coin.tier, rt);
  return Math.trunc((c.chips * n) / c.coin.tier.coins);
}
