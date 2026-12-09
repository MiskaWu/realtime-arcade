// PixiJS 場景（frontend §7、art-direction §4–§6）：每幀讀 state、寫 PixiJS 物件，不回寫 state。
// 圖層：背景 → 行情走線 → 世界（目標 → 子彈 → 砲台 → 特效 add）→ 覆蓋層（名牌、浮動數字、警告、閃光）。
// 自己的砲台永遠在下方：座位 2、3 把世界旋轉 180°（game-rules §4）；文字放在不旋轉的覆蓋層。
import {
  Application,
  BitmapText,
  Container,
  Graphics,
  Point,
  Sprite,
  Text,
  Texture,
} from 'pixi.js';
import type { FederatedPointerEvent } from 'pixi.js';
import { formatInt, formatPrice } from '../shared/format';
import {
  ANGLE_UNITS,
  BULLET_LIFETIME,
  FIELD_H_PX,
  FIELD_W_PX,
  Kind,
  MUZZLE_PX,
  NUM_KINDS,
  ROUND_TICKS,
  SEATS,
  isKind,
  kindSpec,
} from '../shared/rules';
import { FxType } from '../state/fx';
import type { FxEvent } from '../state/fx';
import { bulletPosPx, clampAngle, targetPosPx } from '../state/geom';
import type { Vec } from '../state/geom';
import type { Mirror } from '../state/mirror';
import type { Predictor } from '../state/predict';
import { Effects } from './effects';
import { shiftRightToClear } from './keepout';
import type { ScreenRect } from './keepout';
import { C, seatColor } from './palette';
import { Pool } from './pool';
import { createTextures } from './textures';
import type { Textures } from './textures';

const RAD_PER_UNIT = (Math.PI * 2) / ANGLE_UNITS;
/** 命中閃白／縮放的時長（tick）：120 ms。 */
const HIT_FLASH_TICKS = 2.4;
/** renderTick 已越過超過這麼多 tick 的特效視為過期，不補播（分頁從背景回來）。 */
const FX_STALE_TICKS = 4;
/** 行情走線顯示的 tick 範圍與重畫間隔。 */
const TRACE_SPAN = 400;
const TRACE_STEP = 5;
/** 開火後座的時長（ms）與距離（px）。 */
const RECOIL_MS = 90;
const RECOIL_PX = 4;

/** 每幀輸入：由 app 持有一份、原地更新，不在熱路徑建立物件。 */
export interface FrameInput {
  mirror: Mirror;
  predictor: Predictor;
  renderTick: number;
  now: number;
  dtMs: number;
  mySeat: number;
  aimAngle: number;
  /** 自己的顯示用籌碼（權威籌碼 − 未確認押注）。 */
  displayChips: number;
}

export interface ViewHandlers {
  // 場景只轉述指標事件，不記誰按著（state/fire-input.ts）。角度已夾在合法範圍內。
  /** 主要按鍵按下。 */
  onPointerDown(id: number, angle: number): void;
  /** 移動；hover = 滑鼠（沒有按著也能瞄準）。 */
  onPointerMove(id: number, hover: boolean, angle: number): void;
  onPointerUp(id: number, angle: number): void;
  /** 沒有按著了，但不會有放開事件：被系統取消（來電、系統手勢），或滑鼠兩顆鍵交錯放開。 */
  onPointerCancel(id: number): void;
}

export interface ViewOptions {
  readonly reducedMotion: boolean;
  readonly resolution: number;
}

interface TargetRec {
  id: number;
  seen: number;
  readonly root: Container;
  readonly body: Sprite;
  readonly halo: Sprite;
  readonly fanA: Sprite;
  readonly fanB: Sprite;
}

interface BulletRec {
  key: number;
  seen: number;
  readonly head: Sprite;
  readonly tail: Sprite;
}

interface Cannon {
  readonly root: Container;
  readonly self: Sprite;
  readonly barrel: Sprite;
  readonly flash: Sprite;
  readonly plate: BitmapText;
  angle: number;
  lastFireTick: number;
  recoilAt: number;
  flashFrames: number;
  plateChips: number;
  plateName: string;
  plateFlags: number;
  /** 名牌的預設位置（場地 px）；碰到保留區時實際位置往右讓（fitPlate）。 */
  plateX: number;
  plateY: number;
}

function defaultAngle(seat: number): number {
  return seat < 2 ? (ANGLE_UNITS * 3) / 4 : ANGLE_UNITS / 4;
}

export class GameView {
  private readonly tex: Textures;
  private readonly root = new Container();
  private readonly world = new Container();
  private readonly targetLayer = new Container();
  private readonly bulletLayer = new Container();
  private readonly cannonLayer = new Container();
  private readonly overlay = new Container();
  private readonly effects: Effects;
  private readonly trace = new Graphics();
  private readonly traceLabel: BitmapText;
  private readonly warning: Sprite;
  private readonly flash: Sprite;
  private readonly cannons: Cannon[] = [];
  private readonly targetPool: Pool<TargetRec>;
  private readonly bulletPool: Pool<BulletRec>;
  private readonly targets = new Map<number, TargetRec>();
  private readonly targetList: TargetRec[] = [];
  private readonly bullets = new Map<number, BulletRec>();
  private readonly bulletList: BulletRec[] = [];
  private readonly v: Vec = { x: 0, y: 0 };
  private readonly v2: Vec = { x: 0, y: 0 };
  private readonly tmpPoint = new Point();
  private frameNo = 0;
  private fxCursor = 1;
  private traceTick = -1;
  private seat = 0;
  private flip = false;
  private lastW = 0;
  private lastH = 0;
  /** 疊在畫面上、畫布的字要讓開的 DOM 元件（螢幕 px）；null 表示沒有。 */
  private keepout: ScreenRect | null = null;
  private baseX = 0;
  private baseY = 0;
  private gallery = false;

  private constructor(
    readonly app: Application,
    private readonly handlers: ViewHandlers,
    private readonly opts: ViewOptions,
  ) {
    this.tex = createTextures(app.renderer);
    const tex = this.tex;
    this.effects = new Effects(tex, opts.reducedMotion);

    app.stage.addChild(this.root);
    this.root.interactiveChildren = false;
    this.root.addChild(new Sprite(tex.background));
    this.root.addChild(this.trace);
    this.traceLabel = new BitmapText({
      text: '',
      style: { fontFamily: 'sans-serif', fontSize: 22, fill: C.copper },
    });
    this.traceLabel.anchor.set(1, 1);
    this.root.addChild(this.traceLabel);

    this.world.pivot.set(FIELD_W_PX / 2, FIELD_H_PX / 2);
    this.world.position.set(FIELD_W_PX / 2, FIELD_H_PX / 2);
    this.world.addChild(this.targetLayer, this.bulletLayer, this.cannonLayer, this.effects.layer);
    this.root.addChild(this.world);
    this.root.addChild(this.overlay);

    for (let s = 0; s < SEATS; s++) this.cannons.push(this.makeCannon(s));
    this.overlay.addChild(this.effects.textLayer);

    this.warning = new Sprite(tex.warning);
    this.warning.position.set(0, 120);
    const warnText = new Text({
      text: '警告：顯示卡 Boss 登場',
      style: { fontFamily: 'sans-serif', fontSize: 40, fontWeight: '800', fill: C.silk },
    });
    warnText.anchor.set(0.5);
    warnText.position.set(FIELD_W_PX / 2, 40);
    this.warning.addChild(warnText);
    this.warning.visible = false;
    this.overlay.addChild(this.warning);

    this.flash = new Sprite(Texture.WHITE);
    this.flash.width = FIELD_W_PX;
    this.flash.height = FIELD_H_PX;
    this.flash.tint = C.gold;
    this.flash.visible = false;
    this.overlay.addChild(this.flash);

    this.targetPool = new Pool<TargetRec>(
      () => this.makeTarget(),
      (r) => {
        r.root.visible = false;
        r.root.alpha = 1;
        r.root.scale.set(1);
        r.root.rotation = 0;
        r.body.tint = 0xffffff;
      },
      160,
    );
    this.bulletPool = new Pool<BulletRec>(
      () => this.makeBullet(),
      (r) => {
        r.head.visible = false;
        r.tail.visible = false;
        r.head.alpha = 1;
        r.head.scale.set(1);
        r.head.tint = 0xffffff;
      },
      64,
    );

    const stage = app.stage;
    stage.eventMode = 'static';
    stage.hitArea = app.screen;
    stage.on('pointerdown', (e: FederatedPointerEvent) => {
      // 只有主要按鍵（滑鼠左鍵、觸控、筆）算開火：右鍵會開選單，放開的事件可能收不到，扳機就卡住了
      if (e.button === 0) this.handlers.onPointerDown(e.pointerId, this.aimFromPointer(e));
    });
    stage.on('pointermove', (e: FederatedPointerEvent) => {
      this.handlers.onPointerMove(e.pointerId, e.pointerType === 'mouse', this.aimFromPointer(e));
    });
    const release = (e: FederatedPointerEvent): void => {
      this.handlers.onPointerUp(e.pointerId, this.aimFromPointer(e));
    };
    stage.on('pointerup', release);
    stage.on('pointerupoutside', release);
    // PixiJS 的 EventSystem 沒有向瀏覽器註冊 pointercancel（8.23.0），掛在 stage 上不會被叫到，所以直接聽 canvas
    app.canvas.addEventListener('pointercancel', (e) => {
      this.handlers.onPointerCancel(e.pointerId);
    });
    // 滑鼠同時按兩顆鍵時，先放開的那顆不送 pointerup，只送 buttons 變了的 pointermove；在視窗外放開也可能收不到。
    // 所以放開不只看 pointerup：按著的指標動了，而主要按鍵已經不在 buttons 裡，就是放開了。
    window.addEventListener('pointermove', (e) => {
      if ((e.buttons & 1) === 0) this.handlers.onPointerCancel(e.pointerId);
    });
    // 場地上沒有右鍵選單：macOS 的 Ctrl 加左鍵會跳出選單，放開的事件就收不到
    app.canvas.addEventListener('contextmenu', (e) => {
      e.preventDefault();
    });
    this.setSeat(0);
  }

  static async create(
    host: HTMLElement,
    handlers: ViewHandlers,
    opts: ViewOptions,
  ): Promise<GameView> {
    const app = new Application();
    await app.init({
      background: C.solderDark,
      antialias: true,
      resolution: opts.resolution,
      autoDensity: true,
      resizeTo: host,
      preference: 'webgl',
    });
    app.ticker.minFPS = 10; // 單幀時間上限 100 ms（frontend §5）
    host.appendChild(app.canvas);
    return new GameView(app, handlers, opts);
  }

  /** 自己的座位：決定世界是否旋轉 180°。 */
  setSeat(seat: number): void {
    this.seat = seat;
    this.flip = seat >= 2;
    this.world.rotation = this.flip ? Math.PI : 0;
    this.effects.flip = this.flip;
    for (let s = 0; s < this.cannons.length; s++) {
      const c = this.cannons[s];
      if (c === undefined) continue;
      c.self.visible = s === seat;
      const m = this.muzzleView(s);
      // 名牌放在砲台外側（不擋砲管）：左半場往左、右半場往右
      c.plateX = m.x + (m.x < FIELD_W_PX / 2 ? -130 : 130);
      c.plateY = m.y > FIELD_H_PX / 2 ? m.y - 18 : m.y + 18;
      this.fitPlate(c);
    }
  }

  /** 新的一局：清掉所有顯示物件與特效游標。 */
  resetRound(): void {
    this.releaseAll();
    this.effects.clear();
    this.fxCursor = 1;
    this.traceTick = -1;
    this.trace.clear();
    this.traceLabel.text = '';
    for (let s = 0; s < this.cannons.length; s++) {
      const c = this.cannons[s];
      if (c === undefined) continue;
      c.angle = defaultAngle(s);
      c.lastFireTick = -1;
      c.plateChips = -1;
    }
  }

  /** 分頁從背景回來：不補播特效。 */
  onResume(): void {
    this.effects.clear();
  }

  /** 降解析度（低階裝置，frontend §10）。 */
  setResolution(r: number): void {
    this.app.renderer.resolution = r;
  }

  /** 自己開火（預測）：砲口火光與後座立即播放。 */
  localFire(now: number): void {
    const c = this.cannons[this.seat];
    if (c === undefined) return;
    c.recoilAt = now;
    c.flashFrames = 2;
  }

  /** 自己的開火被拒或逾時：砲口一縷灰煙。 */
  fizzle(angle: number): void {
    const m = MUZZLE_PX[this.seat];
    if (m === undefined) return;
    const r = angle * RAD_PER_UNIT;
    this.effects.fizzle(m[0] + Math.cos(r) * 60, m[1] + Math.sin(r) * 60);
  }

  /** 每幀呼叫。 */
  render(f: FrameInput): void {
    this.layout();
    this.frameNo++;
    const rt = f.renderTick;
    this.drawTargets(f.mirror, rt, f.now);
    this.drawBullets(f, rt);
    this.drawCannons(f, rt);
    this.drawTrace(f.mirror, rt);
    this.playFx(f.mirror, rt);
    this.updateEffects(f.dtMs, f.now);
  }

  /** 對局外（大廳、結算、gallery）：只維持版面與特效。 */
  idle(dtMs: number, now: number): void {
    this.layout();
    this.updateEffects(dtMs, now);
  }

  // ───────────── 目標 ─────────────

  private drawTargets(m: Mirror, rt: number, now: number): void {
    const list = m.displayTargets;
    const frame = this.frameNo;
    const v = this.v;
    for (const t of list) {
      if (rt < t.spawnTick || rt >= t.despawnTick || !isKind(t.kind)) continue;
      let r = this.targets.get(t.id);
      if (r === undefined) {
        r = this.targetPool.acquire();
        r.id = t.id;
        this.setupTarget(r, t.kind);
        this.targets.set(t.id, r);
        this.targetList.push(r);
      }
      r.seen = frame;
      const age = rt - t.spawnTick;
      targetPosPx(t.pathId, t.kind, age, v);
      r.root.position.set(v.x, v.y);
      const sinceHit = rt - t.hitTick;
      const hitNow = sinceHit >= 0 && sinceHit < HIT_FLASH_TICKS;
      r.root.scale.set(hitNow ? 0.92 + (0.08 * sinceHit) / HIT_FLASH_TICKS : 1);
      switch (t.kind) {
        case Kind.MemoryCard:
          r.root.rotation = Math.sin(now / 300 + t.id) * 0.08;
          break;
        case Kind.MemoryModule:
        case Kind.SSD:
        case Kind.Refurb: {
          const w = this.v2;
          targetPosPx(t.pathId, t.kind, age + 0.5, w);
          if (w.x !== v.x || w.y !== v.y) r.root.rotation = Math.atan2(w.y - v.y, w.x - v.x);
          if (t.kind === Kind.Refurb) {
            // 0.6 秒週期明滅（≈1.7 Hz，< 3 Hz）；reduced motion 改為靜態
            r.halo.alpha = this.opts.reducedMotion
              ? 0.7
              : Math.floor(now / 300) % 2 === 0
                ? 1
                : 0.3;
          }
          break;
        }
        case Kind.GPUBoss: {
          const spin = now * (hitNow ? 0.03 : 0.01);
          r.fanA.rotation = spin;
          r.fanB.rotation = spin;
          break;
        }
      }
    }
    // 這一幀沒看到的歸還（原地壓縮）
    let w = 0;
    const recs = this.targetList;
    for (const r of recs) {
      if (r.seen !== frame) {
        this.targets.delete(r.id);
        this.targetPool.release(r);
        continue;
      }
      recs[w++] = r;
    }
    recs.length = w;
  }

  private setupTarget(r: TargetRec, kind: number): void {
    const tex = this.tex.targets[kind - 1];
    if (tex !== undefined) r.body.texture = tex;
    r.halo.visible = kind === Kind.Refurb;
    r.halo.alpha = 1;
    const boss = kind === Kind.GPUBoss;
    r.fanA.visible = boss;
    r.fanB.visible = boss;
    r.root.visible = true;
  }

  private makeTarget(): TargetRec {
    const root = new Container();
    const halo = new Sprite(this.tex.refurbHalo);
    halo.anchor.set(0.5);
    const body = new Sprite(this.tex.targets[0]);
    body.anchor.set(0.5);
    const fanA = new Sprite(this.tex.fan);
    fanA.anchor.set(0.5);
    fanA.position.set(-60, -4);
    const fanB = new Sprite(this.tex.fan);
    fanB.anchor.set(0.5);
    fanB.position.set(60, -4);
    root.addChild(halo, body, fanA, fanB);
    this.targetLayer.addChild(root);
    return { id: 0, seen: 0, root, body, halo, fanA, fanB };
  }

  // ───────────── 子彈 ─────────────

  private drawBullets(f: FrameInput, rt: number): void {
    const frame = this.frameNo;
    const list = f.mirror.displayBullets;
    const pr = f.predictor;
    for (const b of list) {
      if (rt >= b.despawnTick) continue;
      let age = Number.NaN;
      if (b.seat === f.mySeat) age = pr.ageForBullet(b.id, f.now);
      if (Number.isNaN(age)) age = rt - b.fireTick;
      if (age < 0 || age >= BULLET_LIFETIME) continue;
      this.placeBullet(b.id, b.seat, b.angle, b.bet, age, frame);
    }
    // 尚未綁定的預測子彈（key 用負的 client_seq，與 bullet_id 不衝突）
    const act = pr.active;
    for (const p of act) {
      if (p.bound) continue;
      const age = pr.visualAge(p, f.now);
      if (age >= BULLET_LIFETIME) continue;
      this.placeBullet(-p.clientSeq, p.seat, p.angle, p.bet, age, frame);
    }
    let w = 0;
    const recs = this.bulletList;
    for (const r of recs) {
      if (r.seen !== frame) {
        this.bullets.delete(r.key);
        this.bulletPool.release(r);
        continue;
      }
      recs[w++] = r;
    }
    recs.length = w;
  }

  private placeBullet(
    key: number,
    seat: number,
    angle: number,
    bet: number,
    age: number,
    frame: number,
  ): void {
    let r = this.bullets.get(key);
    if (r === undefined) {
      r = this.bulletPool.acquire();
      r.key = key;
      const color = seatColor(seat);
      r.head.tint = color;
      r.tail.tint = color;
      const s = bet >= 5 ? 1.35 : bet >= 2 ? 1.1 : 0.85;
      r.head.scale.set(s);
      r.tail.scale.set(s * 0.7);
      r.head.visible = true;
      this.bullets.set(key, r);
      this.bulletList.push(r);
    }
    r.seen = frame;
    const v = this.v;
    bulletPosPx(seat, angle, age, v);
    r.head.position.set(v.x, v.y);
    if (age > 0.6) {
      bulletPosPx(seat, angle, age - 0.6, v);
      r.tail.position.set(v.x, v.y);
      r.tail.visible = true;
    } else {
      r.tail.visible = false;
    }
  }

  private makeBullet(): BulletRec {
    const tail = new Sprite(this.tex.bullet);
    tail.anchor.set(0.5);
    tail.alpha = 0.35;
    const head = new Sprite(this.tex.bullet);
    head.anchor.set(0.5);
    this.bulletLayer.addChild(tail, head);
    return { key: 0, seen: 0, head, tail };
  }

  // ───────────── 砲台與名牌 ─────────────

  private makeCannon(seat: number): Cannon {
    const m = MUZZLE_PX[seat] ?? [0, 0];
    const root = new Container();
    root.position.set(m[0], m[1]);
    const ring = new Sprite(this.tex.cannonRing);
    ring.anchor.set(0.5);
    ring.tint = seatColor(seat);
    const self = new Sprite(this.tex.cannonRing);
    self.anchor.set(0.5);
    self.scale.set(1.18);
    self.visible = false;
    const barrel = new Sprite(this.tex.barrel);
    barrel.anchor.set(0.5, 0.85);
    barrel.tint = C.copper;
    const flash = new Sprite(this.tex.spark);
    flash.anchor.set(0.5);
    flash.scale.set(4);
    flash.tint = C.gold;
    flash.visible = false;
    root.addChild(barrel, ring, self, flash);
    this.cannonLayer.addChild(root);
    const plate = new BitmapText({
      text: '',
      style: { fontFamily: 'sans-serif', fontSize: 22, fill: C.silk, align: 'center' },
    });
    plate.anchor.set(0.5);
    plate.tint = seatColor(seat);
    this.overlay.addChild(plate);
    return {
      root,
      self,
      barrel,
      flash,
      plate,
      angle: defaultAngle(seat),
      lastFireTick: -1,
      recoilAt: Number.NEGATIVE_INFINITY,
      flashFrames: 0,
      plateChips: -1,
      plateName: '',
      plateFlags: -1,
      plateX: 0,
      plateY: 0,
    };
  }

  private drawCannons(f: FrameInput, rt: number): void {
    // 別人的砲管：指向最近一顆已出膛的子彈；出膛那一刻播後座與火光
    const list = f.mirror.displayBullets;
    for (const b of list) {
      if (b.seat === f.mySeat || b.fireTick > rt) continue;
      const c = this.cannons[b.seat];
      if (c === undefined || b.fireTick <= c.lastFireTick) continue;
      c.lastFireTick = b.fireTick;
      c.angle = b.angle;
      if (rt - b.fireTick < 1) {
        c.recoilAt = f.now;
        c.flashFrames = 2;
      }
    }
    const seats = f.mirror.state.seats;
    for (let s = 0; s < this.cannons.length; s++) {
      const c = this.cannons[s];
      if (c === undefined) continue;
      if (s === f.mySeat) c.angle = f.aimAngle;
      const rad = c.angle * RAD_PER_UNIT;
      const dx = Math.cos(rad);
      const dy = Math.sin(rad);
      const since = f.now - c.recoilAt;
      const recoil = since >= 0 && since < RECOIL_MS ? RECOIL_PX * (1 - since / RECOIL_MS) : 0;
      c.barrel.rotation = rad + Math.PI / 2;
      c.barrel.position.set(-dx * recoil, -dy * recoil);
      c.flash.visible = c.flashFrames > 0;
      if (c.flashFrames > 0) {
        c.flash.position.set(dx * 66, dy * 66);
        c.flashFrames--;
      }
      const seat = seats[s];
      if (seat === undefined) continue;
      const chips = s === f.mySeat ? f.displayChips : seat.chips;
      const flags = (seat.isBot ? 1 : 0) | (seat.connected ? 2 : 0);
      if (chips !== c.plateChips || flags !== c.plateFlags || seat.displayName !== c.plateName) {
        c.plateChips = chips;
        c.plateFlags = flags;
        c.plateName = seat.displayName;
        const tag = seat.isBot ? ' [bot]' : seat.connected ? '' : ' (斷線)';
        const name = seat.displayName === '' ? `座位 ${String(s + 1)}` : seat.displayName;
        c.plate.text = `${String(s + 1)}P ${name}${tag}\n${formatInt(chips)}`;
        this.fitPlate(c); // 字變寬可能碰到保留區
      }
    }
  }

  /** 座位 s 的砲口在覆蓋層（不旋轉）上的位置。 */
  private muzzleView(s: number): Vec {
    const m = MUZZLE_PX[s] ?? [0, 0];
    const v = this.v2;
    v.x = this.flip ? FIELD_W_PX - m[0] : m[0];
    v.y = this.flip ? FIELD_H_PX - m[1] : m[1];
    return v;
  }

  private aimFromPointer(e: FederatedPointerEvent): number {
    const p = this.root.toLocal(e.global, undefined, this.tmpPoint);
    const x = this.flip ? FIELD_W_PX - p.x : p.x;
    const y = this.flip ? FIELD_H_PX - p.y : p.y;
    const m = MUZZLE_PX[this.seat] ?? [0, 0];
    const units = Math.atan2(y - m[1], x - m[0]) / RAD_PER_UNIT;
    return clampAngle(this.seat, units);
  }

  // ───────────── 行情走線 ─────────────

  /** 場地底部一條銅箔走線畫出「目前最熱」零件的走勢（art-direction §4）；每 5 tick 重畫。 */
  private drawTrace(m: Mirror, rt: number): void {
    const t = Math.min(ROUND_TICKS, Math.max(0, Math.floor(rt)));
    const t5 = t - (t % TRACE_STEP);
    if (t5 === this.traceTick) return;
    this.traceTick = t5;
    const log = m.log;
    if (log.havePrice[t5] !== 1) return;
    let hot = 0;
    let best = -1;
    for (let k = 0; k < NUM_KINDS; k++) {
      const p = log.prices[t5 * NUM_KINDS + k] ?? 0;
      if (p > best) {
        best = p;
        hot = k;
      }
    }
    const back = Math.max(0, t5 - 40);
    const before = log.havePrice[back] === 1 ? (log.prices[back * NUM_KINDS + hot] ?? best) : best;
    const color = best > before * 1.02 ? C.up : best < before * 0.98 ? C.down : C.copper;
    const g = this.trace;
    g.clear();
    const start = t5 - TRACE_SPAN;
    let started = false;
    let lastX = 0;
    let lastY = 0;
    for (let i = Math.max(0, start); i <= t5; i += TRACE_STEP) {
      if (log.havePrice[i] !== 1) continue;
      const p = log.prices[i * NUM_KINDS + hot] ?? 10000;
      lastX = ((i - start) / TRACE_SPAN) * (FIELD_W_PX - 40) + 20;
      lastY = Math.min(860, Math.max(640, 780 - Math.log2(p / 10000) * 70));
      if (started) g.lineTo(lastX, lastY);
      else g.moveTo(lastX, lastY);
      started = true;
    }
    if (!started) return;
    g.stroke({ width: 4, color, alpha: 0.45 });
    g.circle(lastX, lastY, 6).fill({ color, alpha: 0.7 });
    this.traceLabel.tint = color;
    this.traceLabel.position.set(Math.min(lastX, FIELD_W_PX - 24), lastY - 12);
    this.traceLabel.text = `${kindSpec(hot + 1).short} ${formatPrice(best)}`;
  }

  // ───────────── 特效 ─────────────

  private playFx(m: Mirror, rt: number): void {
    const fx = m.fx;
    let seq = Math.max(this.fxCursor, fx.oldest());
    for (; seq < fx.next; seq++) {
      const e = fx.get(seq);
      if (e === undefined) continue;
      if (e.tick > rt) break;
      if (rt - e.tick <= FX_STALE_TICKS) this.playOne(e);
    }
    this.fxCursor = seq;
  }

  private playOne(e: FxEvent): void {
    switch (e.type) {
      case FxType.Hit:
        this.effects.hit(e.x, e.y);
        return;
      case FxType.Kill: {
        const jackpot = isKind(e.kind) && kindSpec(e.kind).multiplier >= 30;
        this.effects.kill(e.x, e.y, e.amount, false, jackpot);
        if (e.kind === Kind.Refurb) this.effects.genuine(e.x, e.y);
        return;
      }
      case FxType.FakeReveal:
        this.effects.kill(e.x, e.y, 0, true, false);
        return;
      case FxType.Boss:
        this.effects.bossWarning();
        return;
      default:
        return; // 新聞由 HUD 顯示；Expire 沒有畫面
    }
  }

  private updateEffects(dtMs: number, now: number): void {
    const fx = this.effects;
    fx.update(dtMs);
    if (fx.shakeMs > 0) {
      this.root.position.set(
        this.baseX + (Math.random() - 0.5) * 12 * this.root.scale.x,
        this.baseY + (Math.random() - 0.5) * 12 * this.root.scale.y,
      );
    } else {
      this.root.position.set(this.baseX, this.baseY);
    }
    this.flash.visible = fx.flashMs > 0;
    if (fx.flashMs > 0) this.flash.alpha = (fx.flashMs / 500) * 0.45;
    this.warning.visible = fx.warningMs > 0;
    if (fx.warningMs > 0) {
      this.warning.alpha = this.opts.reducedMotion ? 0.9 : 0.65 + 0.3 * Math.sin(now / 160);
    }
  }

  // ───────────── 版面 ─────────────

  /** 疊在畫面上的 DOM 元件（左上角的回大廳膠囊）：名牌碰到時往右讓。 */
  setKeepout(r: ScreenRect | null): void {
    this.keepout = r;
    for (const c of this.cannons) this.fitPlate(c);
  }

  /** 測試用：各座位名牌在螢幕上的外框（CSS px）。 */
  plateRects(): { seat: number; x: number; y: number; w: number; h: number }[] {
    return this.cannons.map((c, seat) => {
      const b = c.plate.getBounds();
      return { seat, x: b.x, y: b.y, w: b.width, h: b.height };
    });
  }

  /** 名牌放回預設位置，碰到保留區就往右讓（keepout.ts）。在螢幕 px 算：膠囊大小不隨場地縮放。 */
  private fitPlate(c: Cannon): void {
    const k = this.root.scale.x;
    const w = c.plate.width;
    const h = c.plate.height;
    const r = {
      x: this.baseX + (c.plateX - w / 2) * k,
      y: this.baseY + (c.plateY - h / 2) * k,
      w: w * k,
      h: h * k,
    };
    c.plate.position.set(c.plateX + shiftRightToClear(r, this.keepout) / k, c.plateY);
  }

  /** letterbox：邏輯 1600×900 等比縮放置中；只在畫布大小改變時重算。 */
  private layout(): void {
    const w = this.app.screen.width;
    const h = this.app.screen.height;
    if (w === this.lastW && h === this.lastH) return;
    this.lastW = w;
    this.lastH = h;
    const s = Math.min(w / FIELD_W_PX, h / FIELD_H_PX);
    this.root.scale.set(s);
    this.baseX = (w - FIELD_W_PX * s) / 2;
    this.baseY = (h - FIELD_H_PX * s) / 2;
    this.root.position.set(this.baseX, this.baseY);
    for (const c of this.cannons) this.fitPlate(c); // 場地縮放變了，名牌在螢幕上的位置跟著變
  }

  private releaseAll(): void {
    for (const r of this.targetList) {
      this.targets.delete(r.id);
      this.targetPool.release(r);
    }
    this.targetList.length = 0;
    for (const r of this.bulletList) {
      this.bullets.delete(r.key);
      this.bulletPool.release(r);
    }
    this.bulletList.length = 0;
  }

  /**
   * 占位素材的靜態展示（`?gallery=1`，僅測試建置）：每種目標、四座砲台、名牌，固定位置、無亂數。
   * L4 placeholder-visual 以此截圖比對。
   */
  showGallery(): void {
    this.gallery = true;
    this.releaseAll();
    const xs = [220, 480, 760, 1060, 1300];
    for (let k = 1; k <= NUM_KINDS; k++) {
      const r = this.targetPool.acquire();
      r.id = -k;
      this.setupTarget(r, k);
      r.root.position.set(xs[k - 1] ?? 0, k === Kind.GPUBoss ? 450 : 300);
      r.halo.alpha = 1;
      this.targetList.push(r);
    }
    const angles = [2800, 3400, 700, 1300];
    for (let s = 0; s < this.cannons.length; s++) {
      const c = this.cannons[s];
      if (c === undefined) continue;
      c.angle = angles[s] ?? defaultAngle(s);
      const rad = c.angle * RAD_PER_UNIT;
      c.barrel.rotation = rad + Math.PI / 2;
      c.plate.text = `${String(s + 1)}P 示範\n${formatInt(1000)}`;
      this.fitPlate(c);
      for (let i = 0; i < 3; i++) {
        const b = this.bulletPool.acquire();
        b.head.tint = seatColor(s);
        b.head.visible = true;
        bulletPosPx(s, c.angle, 6 + i * 5, this.v);
        b.head.position.set(this.v.x, this.v.y);
        b.key = -1000 - s * 10 - i;
        this.bulletList.push(b);
      }
    }
  }

  get isGallery(): boolean {
    return this.gallery;
  }
}
