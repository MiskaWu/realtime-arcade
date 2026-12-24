// 組裝（frontend §1、§4）：登入 → 配對 → 連線 → 主迴圈；把 net 的領域事件交給 state，再讓 view／ui 讀。
import { ApiError, guestLogin, joinMatch, resolveWsUrl } from '../net/api';
import type { FetchFn, GuestLogin, JoinMatch } from '../net/api';
import { Connection } from '../net/connection';
import type { ConnStatus, Scheduler, SocketFactory } from '../net/connection';
import type {
  FrameMsg,
  RoundResultMsg,
  ServerMsg,
  SnapshotMsg,
  WelcomeMsg,
} from '../shared/domain';
import {
  ANGLE_RANGE,
  BETS,
  COUNTDOWN_TICKS,
  ErrorCode,
  NUM_KINDS,
  PRICE_ONE,
  Phase,
  ROUND_TICKS,
  RULES_VERSION,
  RejectReason,
  SEATS,
  TICK_MS,
  isPlayingPhase,
} from '../shared/rules';
import { FireInput } from '../state/fire-input';
import { HeldInputs, resultReady } from '../state/result-guard';
import { ClockSync, RenderDelay } from '../state/clock';
import { CheckpointLog } from '../state/checkpoints';
import { HashHistory } from '../state/hash';
import { Mirror } from '../state/mirror';
import type { MirrorState } from '../state/model';
import { Predictor, SUSPICIOUS_TIMEOUTS } from '../state/predict';
import { toHex } from '../state/prf';
import { inventoryValue } from '../state/score';
import { verifyRound } from '../state/verify';
import type { VerifyItem } from '../state/verify';
import { Hud, newHudModel } from '../ui/hud';
import { Lobby } from '../ui/lobby';
import { LobbyLink, leaveNeedsConfirm } from '../ui/lobby-link';
import { ResultPanel, VerifyPanel } from '../ui/result';
import { GameView } from '../view/scene';
import type { FrameInput } from '../view/scene';
import type { TimeSource } from './clock';
import { log } from './log';

/** 配對 503 的最多重試次數（每次照 Retry-After，預設 1 秒）。 */
const JOIN_RETRIES = 20;
/** 結算面板在 renderTick 越過 1800 後多久出現（art-direction §7）。 */
const RESULT_DELAY_MS = 500;
/** 空白鍵看實體鍵（code），不看字元（key）：macOS 按著 Option 時字元會變，按下和放開就對不起來。 */
const SPACE = 'Space';
/** 結算防誤觸要記的按鍵：會按到有焦點的按鈕的那幾個。 */
const HELD_KEYS: readonly string[] = [SPACE, 'Enter', 'NumpadEnter'];
/**
 * macOS 按著 Cmd 時，瀏覽器收不到其他鍵的放開（#69）：Cmd 按下或放開，按著的鍵一律當成放開，
 * 之後要重新按才算（lessons L-921）。看字元（key）：左右兩顆 Cmd 的實體鍵 code 不同。
 */
const META = 'Meta';

/** 結算走到哪：還沒輪到 → 等 RESULT_DELAY_MS → 面板出現、按鈕先停用 → 按鈕開放。 */
type ResultStage = 'none' | 'delay' | 'guarded' | 'open';
/** 低階裝置判定：PLAYING 開始後 3 秒內平均 FPS < 45 → 解析度降到 1（frontend §10）。 */
const LOWEND_WINDOW_MS = 3000;
const LOWEND_FPS = 45;
/** 方向鍵微調角度的步幅（1/4096 圈）。 */
const KEY_AIM_STEP = 24;

export interface GameDeps {
  readonly clock: TimeSource;
  readonly fetchFn: FetchFn;
  /** 服務根：API 與 WebSocket 網址都對它解析（protocol.md §4「網址的基準」）。瀏覽器傳 document.baseURI。 */
  readonly serviceRoot: string;
  readonly socketFactory: SocketFactory;
  readonly sched: Scheduler;
  readonly build: string;
  readonly reducedMotion: boolean;
  readonly showDebug: boolean;
  /** 測試建置：每個 tick 記下雜湊供 hashAt() 查詢。 */
  readonly recordHashes: boolean;
}

function defaultAim(seat: number): number {
  const r = ANGLE_RANGE[seat] ?? [0, 0];
  return Math.round((r[0] + r[1]) / 2);
}

export class Game {
  readonly mirror = new Mirror();
  readonly predictor = new Predictor();
  readonly clockSync = new ClockSync();
  readonly delay = new RenderDelay();
  readonly hashes = new HashHistory(200);
  /** 測試建置：整局每個快照點的帳（lessons L-902）。 */
  readonly checkpoints = new CheckpointLog();
  /** 扳機：按下就開、按住連射、冷卻中的那一下補開（art-direction §8）。 */
  private readonly input = new FireInput();
  private readonly held = new HeldInputs();
  view: GameView | null = null;
  seat = 0;
  roomId = '';
  welcome: WelcomeMsg | null = null;
  result: RoundResultMsg | null = null;
  bet: number = BETS[0] ?? 1;
  aimAngle = defaultAim(0);
  renderTick = 0;
  connStatus: ConnStatus = 'closed';
  statusText = '';
  lastVerify: readonly VerifyItem[] = [];

  private conn: Connection | null = null;
  private login: GuestLogin | null = null;
  private name = '玩家';
  private welcomeCount = 0;
  private expectSnapshot = false;
  private finalState: MirrorState | null = null;
  private resultStage: ResultStage = 'none';
  /** 進入目前這一步的時間。 */
  private resultStageAt = 0;
  private lastPhase: number = Phase.Unspecified;
  /** 收到 PhaseChanged(COUNTDOWN) 的時刻；開局倒數的 3、2、1 從這裡數（協定不帶截止時刻）。 */
  private countdownAt = 0;
  private lastFrameAt = 0;
  private lowEndStart = 0;
  private lowEndFrames = 0;
  private lowEndDone = false;
  private inRoom = false;
  /**
   * 暫停輸入的原因：「請轉橫向」蓋住畫面（frontend §10）、回大廳的確認框開著。
   * 任何一個還在就暫停；各自開關，不會一方關掉時順手恢復另一方的暫停。
   */
  private readonly pauses = new Set<'portrait' | 'leave-confirm'>();
  /** 扳機每幀用的開火動作；建一次，不在熱路徑建立閉包。 */
  private readonly fireAtAim = (): number => this.requestFire(this.aimAngle, this.bet, false);
  private readonly hudModel = newHudModel();
  private readonly frame: FrameInput;
  private readonly hud: Hud;
  private readonly lobby: Lobby;
  private readonly resultPanel: ResultPanel;
  private readonly verifyPanel: VerifyPanel;
  private readonly lobbyLink: LobbyLink;

  constructor(
    overlay: HTMLElement,
    private readonly deps: GameDeps,
  ) {
    this.frame = {
      mirror: this.mirror,
      predictor: this.predictor,
      renderTick: 0,
      now: 0,
      dtMs: 0,
      mySeat: 0,
      aimAngle: this.aimAngle,
      plateChips: [0, 0, 0, 0],
    };
    this.hud = new Hud(
      overlay,
      {
        onBet: (b) => {
          this.setBet(b);
        },
      },
      deps.showDebug,
    );
    this.lobby = new Lobby(overlay, {
      onStart: (name) => {
        void this.start(name);
      },
    });
    this.resultPanel = new ResultPanel(overlay, {
      onAgain: () => {
        void this.again();
      },
      onVerify: () => {
        this.runVerify();
      },
    });
    this.verifyPanel = new VerifyPanel(overlay, () => {
      this.verifyPanel.hide();
      this.resultPanel.root.hidden = false;
      this.resultPanel.focusVerify(); // 焦點回到打開驗牌的按鈕，不掉到頁面本身（#69）
    });
    // 最後建立：DOM 順序在面板之後，鍵盤 Tab 從遊戲內容開始；外觀上由 CSS 固定在左上角最上層
    this.lobbyLink = new LobbyLink(overlay, {
      needsConfirm: () => leaveNeedsConfirm(this.inRoom, this.mirror.state.phase),
      onModalChange: (open) => {
        this.setPause('leave-confirm', open);
      },
    });
  }

  /** 建立 PixiJS 場景並掛上主迴圈。 */
  async init(stage: HTMLElement, resolution: number): Promise<void> {
    const view = await GameView.create(
      stage,
      {
        onPointerDown: (id, a) => {
          // 按開火也是略過滿版演出（開頭 1 秒不算，art-direction §6）；不管有沒有略過，這一下照常開火
          this.view?.skipShow(this.deps.clock.now());
          if (!this.acceptsInput() || !this.input.pointerDown(id)) return;
          this.aimAngle = a;
          this.pollTrigger(this.deps.clock.now()); // 按下的當下就試一次，不等下一幀
        },
        onPointerMove: (id, hover, a) => {
          if (this.input.aims(id, hover)) this.aimAngle = a;
        },
        onPointerUp: (id, a) => {
          if (this.input.pointerUp(id)) this.aimAngle = a;
        },
        onPointerCancel: (id) => {
          this.input.pointerUp(id);
        },
      },
      { reducedMotion: this.deps.reducedMotion, resolution },
    );
    this.view = view;
    // 名牌讓開左上角的回大廳膠囊：量它在畫面上的實際外框，視窗大小變了再量一次
    const keepout = (): void => {
      const r = this.lobbyLink.root.getBoundingClientRect();
      view.setKeepout(r.width > 0 ? { x: r.left, y: r.top, w: r.width, h: r.height } : null);
    };
    keepout();
    window.addEventListener('resize', keepout);
    view.app.ticker.add((t) => {
      this.tick(t.deltaMS);
      this.lobbyLink.sync();
    });
    document.addEventListener('visibilitychange', () => {
      // 放開的事件可能收不到，一律放開
      if (document.hidden) this.onFocusLost();
      else view.onResume();
    });
    window.addEventListener('blur', () => {
      this.onFocusLost();
    });
    this.trackHeld();
    window.addEventListener('keydown', (e) => {
      this.onKeyDown(e);
    });
    window.addEventListener('keyup', (e) => {
      this.onKeyUp(e);
    });
  }

  showGallery(): void {
    this.lobby.hide();
    // 素材展示頁不是遊戲畫面，不放回大廳；截圖基準也不用跟著平台外觀改
    this.lobbyLink.hide();
    this.view?.setKeepout(null);
    this.view?.showGallery();
  }

  /** 測試建置：在 gallery 上播一次演出（test hook）；seat 是擊殺者，預設自己。 */
  demoFx(what: string, kind: number, seat: number = this.seat): void {
    this.view?.demoFx(what, kind, seat);
  }

  // ───────────── 登入與配對 ─────────────

  async start(name: string): Promise<void> {
    this.name = name;
    this.lobby.setBusy(true, '登入中…');
    try {
      this.login ??= await guestLogin(this.deps.fetchFn, this.deps.serviceRoot, name);
      this.lobby.setBusy(true, '配對中…（最多等 3 秒湊人，不足由 bot 補位）');
      const j = await this.join(this.login.accessToken);
      this.enterRoom(j);
    } catch (e: unknown) {
      if (e instanceof ApiError && e.code === ErrorCode.Unauthenticated) this.login = null;
      const msg = e instanceof Error ? e.message : String(e);
      log.warn('配對失敗', msg);
      this.lobby.setError(`無法開始：${msg}`);
    }
  }

  private async join(token: string): Promise<JoinMatch> {
    for (let i = 0; ; i++) {
      try {
        return await joinMatch(this.deps.fetchFn, this.deps.serviceRoot, token);
      } catch (e: unknown) {
        if (!(e instanceof ApiError) || e.status !== 503 || i >= JOIN_RETRIES) throw e;
        const wait = Math.max(0.2, e.retryAfterSec ?? 1) * 1000;
        this.lobby.setBusy(true, `伺服器忙碌，${String(Math.ceil(wait / 1000))} 秒後重試…`);
        await new Promise<void>((resolve) => {
          this.deps.sched.setTimeout(resolve, wait);
        });
      }
    }
  }

  private async again(): Promise<void> {
    this.leaveRoom();
    this.resultPanel.hide();
    this.verifyPanel.hide();
    this.lobby.show();
    await this.start(this.name);
  }

  private enterRoom(j: JoinMatch): void {
    this.leaveRoom();
    this.mirror.reset();
    this.predictor.reset();
    this.clockSync.reset();
    this.delay.reset();
    this.hashes.clear();
    this.checkpoints.clear();
    this.hud.reset();
    this.view?.resetRound();
    this.seat = j.seat;
    this.roomId = j.roomId;
    this.welcome = null;
    this.result = null;
    this.finalState = null;
    this.resultStage = 'none';
    this.resultStageAt = 0;
    this.welcomeCount = 0;
    this.expectSnapshot = false;
    this.lastPhase = Phase.Unspecified;
    this.renderTick = 0;
    this.lowEndStart = 0;
    this.lowEndFrames = 0;
    this.aimAngle = defaultAim(j.seat);
    this.view?.setSeat(j.seat);
    this.lastVerify = [];
    this.inRoom = true;
    const conn = new Connection({
      url: resolveWsUrl(j.wsUrl, this.deps.serviceRoot),
      roomToken: j.roomToken,
      clientBuild: this.deps.build,
      factory: this.deps.socketFactory,
      sched: this.deps.sched,
      lastSeenTick: () => this.mirror.state.tick,
      onMessage: (msg, at) => {
        this.onMessage(msg, at);
      },
      onStatus: (s, detail) => {
        this.onStatus(s, detail);
      },
    });
    this.conn = conn;
    this.lobby.hide();
    this.hud.show();
    conn.start();
  }

  private leaveRoom(): void {
    this.inRoom = false;
    this.input.releaseAll();
    if (this.conn !== null) {
      this.conn.close();
      this.conn = null;
    }
  }

  // ───────────── 伺服器訊息 ─────────────

  private onStatus(s: ConnStatus, detail: string): void {
    this.connStatus = s;
    switch (s) {
      case 'open':
      case 'connecting':
        this.statusText = '';
        return;
      case 'reconnecting':
        this.statusText = `重新連線中…（${detail}）`;
        if (this.deps.recordHashes) this.checkpoints.drop(this.mirror.state.tick);
        return;
      case 'closed':
        this.statusText = '';
        return;
      case 'failed':
        this.statusText = detail;
        log.warn('連線失敗', detail);
        if (this.result === null) {
          this.hud.hide();
          this.lobby.show();
          this.lobby.setError(detail);
          this.inRoom = false;
          this.input.releaseAll();
        }
        return;
    }
  }

  private onMessage(msg: ServerMsg, at: number): void {
    switch (msg.type) {
      case 'welcome':
        this.onWelcome(msg.welcome);
        return;
      case 'snapshot':
        this.onSnapshot(msg.snapshot, at);
        return;
      case 'frame':
        this.onFrame(msg.frame, at);
        return;
      case 'fireRejected': {
        const r = msg.rejected;
        this.mirror.applyOwnReject(this.seat, r.clientSeq);
        const p = this.predictor.reject(r.clientSeq, r.reason, at);
        if (p !== null) this.view?.fizzle(p.angle);
        // 抖押注鈕是提示「改押注」。太快被退多半是網路抖動，抖了會被看成籌碼不夠（art-direction §6）
        if (r.reason !== RejectReason.RateLimited) this.hud.shakeBets();
        return;
      }
      case 'pong': {
        // 開局前（WAITING、COUNTDOWN）sim tick 固定 0，樣本沒有意義（netcode §4）
        if (!isPlayingPhase(this.mirror.state.phase)) return;
        const p = msg.pong;
        this.clockSync.addSample(p.clientTimeMs, at, p.serverTick, p.tickElapsedMs);
        return;
      }
      case 'roundResult':
        this.result = msg.result;
        this.finalState =
          this.mirror.state.tick === ROUND_TICKS ? structuredClone(this.mirror.state) : null;
        return;
      case 'error':
        log.warn('伺服器錯誤', msg.error.code, msg.error.message);
        return;
    }
  }

  private onWelcome(w: WelcomeMsg): void {
    if (w.rulesVersion !== RULES_VERSION) {
      this.statusText = `規則版本不符（伺服器 ${String(w.rulesVersion)}，本機 ${String(RULES_VERSION)}），請重新整理頁面`;
      this.leaveRoom();
      return;
    }
    this.welcome = w;
    this.welcomeCount++;
    if (w.seat !== this.seat) {
      this.seat = w.seat;
      this.view?.setSeat(w.seat);
    }
    this.roomId = w.roomId;
    this.hud.setCommit(toHex(w.seedCommit));
    this.expectSnapshot = true;
    if (this.welcomeCount > 1) {
      // 重連：時鐘同步重新起跳（netcode §9）；Ping 連發由 Connection 在連上時送出
      this.clockSync.reset();
    }
  }

  /**
   * 測試建置：比對快照之前本機自己算出的雜湊；tick 對不上記空字串（和 Mirror.reconcile 的判定相同）。
   * 連線或重連後整個載入的那一份沒有本機雜湊，回傳 null。
   */
  private localBefore(s: SnapshotMsg): string | null {
    if (this.expectSnapshot) return null;
    return this.mirror.state.tick === s.tick ? this.mirror.hash() : '';
  }

  private onSnapshot(s: SnapshotMsg, at: number): void {
    const me = s.players.find((p) => p.seat === this.seat);
    const lastSeq = me?.lastClientSeq ?? 0;
    const local = this.deps.recordHashes ? this.localBefore(s) : null;
    if (this.expectSnapshot) {
      // 連線或重連後的第一個快照：整個取代鏡像
      this.expectSnapshot = false;
      this.mirror.loadSnapshot(s);
      this.view?.onResume(); // 不補播（art-direction §6）：數字從快照的值開始，飛到一半的金幣也一起收掉
      this.predictor.onSnapshot(this.seat, lastSeq, s.bullets, at, this.welcomeCount > 1);
    } else if (!this.mirror.reconcile(s)) {
      const d = this.mirror.lastDesync;
      log.warn('去同步', d?.tick, d?.local, d?.remote);
      this.view?.onResume(); // 去同步時也是整個換成快照，同上
      this.predictor.onSnapshot(this.seat, lastSeq, s.bullets, at, false);
    }
    if (this.deps.recordHashes) {
      this.hashes.record(s.tick, this.mirror.hash());
      this.checkpoints.snapshot(s.tick, local, s.stateHash);
    }
    this.onPhase();
    this.conn?.setFrameWatchdog(isPlayingPhase(this.mirror.state.phase));
  }

  private onFrame(f: FrameMsg, at: number): void {
    const cs = this.clockSync;
    if (f.tick > 0) {
      cs.onFrame(f.tick, at);
      if (cs.hasEstimate) this.delay.onFrameLag(at + cs.offsetMs - f.tick * TICK_MS);
    }
    this.lastFrameAt = at;
    this.mirror.applyFrame(f);
    for (const ev of f.events) {
      if (ev.type === 'bulletFired' && ev.seat === this.seat) {
        this.predictor.bind(ev.clientSeq, ev.bulletId, ev.fireTick, at);
      }
    }
    if (this.deps.recordHashes) this.hashes.record(f.tick, this.mirror.hash());
    this.onPhase();
  }

  /** 階段切換：PLAYING 開始時 Ping 連發、啟用斷線判定；結算後停用。 */
  private onPhase(): void {
    const p = this.mirror.state.phase;
    if (p === this.lastPhase) return;
    const prev = this.lastPhase;
    this.lastPhase = p;
    if (p === Phase.Countdown) this.countdownAt = this.deps.clock.now();
    if (p === Phase.Playing && !isPlayingPhase(prev)) {
      this.clockSync.reset();
      this.conn?.pingBurst();
      this.conn?.setFrameWatchdog(true);
    } else if (!isPlayingPhase(p)) {
      this.conn?.setFrameWatchdog(false);
    }
  }

  // ───────────── 開火 ─────────────

  setBet(b: number): void {
    if (BETS.includes(b)) this.bet = b;
  }

  /** 自己目前的權威籌碼。 */
  chips(): number {
    return this.mirror.state.seats[this.seat]?.chips ?? 0;
  }

  /** 扳機靜下來了：放開之後該補開的那一發已經開完或丟掉（測試鉤子用，lessons L-902）。 */
  get triggerIdle(): boolean {
    return this.input.idle;
  }

  /** 能花的籌碼：權威籌碼 − 未確認押注（netcode §6）。本地預檢與押注鈕能不能按都看這個。 */
  spendableChips(): number {
    return this.chips() - this.predictor.pendingBets();
  }

  /**
   * 畫面時刻 rt 的籌碼，給 HUD（籌碼、分數）與名牌：派彩、退還等畫面演到才算進去，和特效同一條時間線
   * （lessons L-907）。自己的開火照預測立刻扣。不會是負的（lessons L-914）。
   */
  private shownChips(seat: number, rt: number): number {
    const pending = seat === this.seat ? this.predictor.pendingBets() : 0;
    return this.mirror.chipsAt(seat, rt, this.seat, pending);
  }

  /**
   * UI 與測試鉤子共用的開火路徑（netcode §6）。回傳 client_seq；本地預檢不通過回傳 −RejectReason；
   * 連線不在回傳 0。unchecked = true 只給測試用（故意觸發伺服器拒絕）。
   */
  requestFire(angle: number, bet: number, unchecked: boolean): number {
    const now = this.deps.clock.now();
    if (!unchecked) {
      const r = this.predictor.precheck({
        phase: this.mirror.state.phase,
        seat: this.seat,
        angle,
        bet,
        spendableChips: this.spendableChips(),
        now,
      });
      if (r !== 0) return -r;
    }
    const conn = this.conn;
    if (conn === null || !this.inRoom) return 0;
    const d = this.delay.value(now);
    const lEst = this.clockSync.rttMs / 2 + TICK_MS / 2 + d * TICK_MS;
    const p = this.predictor.create(now, this.seat, angle, bet, this.renderTick, lEst);
    const sent = conn.sendFire(p.clientSeq, angle, bet, this.clockSync.serverTick(now));
    if (!sent) {
      this.predictor.reject(p.clientSeq, 0, now);
      return 0;
    }
    this.view?.localFire(now);
    return p.clientSeq;
  }

  private onFocusLost(): void {
    this.input.releaseAll();
    this.held.releaseAll();
  }

  /** 記下整個頁面會按到按鈕的輸入，結算防誤觸用（state/result-guard.ts）。 */
  private trackHeld(): void {
    const clock = this.deps.clock;
    const pointer = (id: number): string => `pointer${String(id)}`;
    const isKey = (code: string): boolean => HELD_KEYS.includes(code);
    const releaseKeys = (): void => {
      for (const k of HELD_KEYS) this.held.release(k, clock.now());
    };
    const opts = { capture: true };
    window.addEventListener(
      'pointerdown',
      (e) => {
        this.held.press(pointer(e.pointerId), clock.now());
      },
      opts,
    );
    const up = (e: PointerEvent): void => {
      this.held.release(pointer(e.pointerId), clock.now());
    };
    window.addEventListener('pointerup', up, opts);
    window.addEventListener('pointercancel', up, opts);
    window.addEventListener(
      'pointermove',
      (e) => {
        if (e.buttons === 0) up(e); // 在視窗外放開時收不到 pointerup
      },
      opts,
    );
    window.addEventListener(
      'keydown',
      (e) => {
        if (e.key === META) releaseKeys();
        if (isKey(e.code)) this.held.press(e.code, clock.now());
      },
      opts,
    );
    window.addEventListener(
      'keyup',
      (e) => {
        if (e.key === META) releaseKeys();
        if (isKey(e.code)) this.held.release(e.code, clock.now());
      },
      opts,
    );
  }

  private acceptsInput(): boolean {
    return this.inRoom && this.pauses.size === 0;
  }

  /** 「請轉橫向」蓋住畫面時暫停輸入、轉回來恢復（main.ts）。 */
  setInputPaused(paused: boolean): void {
    this.setPause('portrait', paused);
  }

  /** 暫停或恢復一個原因；暫停時按著的一律放開。 */
  private setPause(reason: 'portrait' | 'leave-confirm', on: boolean): void {
    if (on) {
      this.pauses.add(reason);
      this.input.releaseAll();
    } else {
      this.pauses.delete(reason);
    }
  }

  /** 扳機要開就開；籌碼不夠被擋下時押注鈕抖一下，提示改押注（被擋就停，只會抖這一次）。 */
  private pollTrigger(now: number): void {
    const r = this.input.poll(now, this.predictor.readyAt(), this.fireAtAim);
    if (r === -RejectReason.InsufficientChips) this.hud.shakeBets();
  }

  private onKeyDown(e: KeyboardEvent): void {
    if (e.key === META) {
      this.releaseKeyFire();
      return;
    }
    if (e.code === SPACE) {
      // 在對局中按下的空白鍵，一路按著到放開都歸開火：結算畫面在按著時出現，
      // 自動重複的 keydown 與放開的 keyup 也不會按到它有焦點的按鈕（art-direction §8）
      if (!e.repeat) {
        this.view?.skipShow(this.deps.clock.now()); // 按開火也是略過滿版演出
        this.input.spaceUp(); // 新的一次按壓：上一次的放開可能沒收到
        if (this.acceptsInput() && !(e.target instanceof HTMLInputElement)) {
          this.input.spaceDown();
          this.pollTrigger(this.deps.clock.now());
        }
      }
      if (this.input.spaceHeld) e.preventDefault();
      return;
    }
    if (e.target instanceof HTMLInputElement || !this.acceptsInput()) return;
    const r = ANGLE_RANGE[this.seat] ?? [0, 0];
    // 座位 2、3 的世界旋轉 180°：畫面上的左右與角度增減方向相反
    const dir = this.seat >= 2 ? -1 : 1;
    switch (e.key) {
      case 'ArrowLeft':
        this.aimAngle = Math.max(r[0], Math.min(r[1], this.aimAngle - KEY_AIM_STEP * dir));
        break;
      case 'ArrowRight':
        this.aimAngle = Math.max(r[0], Math.min(r[1], this.aimAngle + KEY_AIM_STEP * dir));
        break;
      case '1':
      case '2':
      case '3':
        this.setBet(BETS[Number(e.key) - 1] ?? this.bet);
        break;
      default:
        return;
    }
    e.preventDefault();
  }

  /** 見 META：空白鍵的開火當成放開。 */
  private releaseKeyFire(): void {
    if (this.input.spaceHeld) this.input.spaceUp();
  }

  private onKeyUp(e: KeyboardEvent): void {
    if (e.key === META) {
      this.releaseKeyFire();
      return;
    }
    if (e.code !== SPACE || !this.input.spaceHeld) return;
    e.preventDefault();
    this.input.spaceUp();
  }

  // ───────────── 主迴圈 ─────────────

  private tick(dtMs: number): void {
    const view = this.view;
    if (view === null) return;
    const now = this.deps.clock.now();
    if (!this.inRoom && this.result === null) {
      view.idle(dtMs, now);
      return;
    }
    const cs = this.clockSync;
    cs.update();
    this.delay.update(now, cs.rttMs);
    const s = this.mirror.state;
    if (isPlayingPhase(s.phase) || s.phase === Phase.Settling) {
      if (cs.hasEstimate) {
        const rt = cs.serverTick(now) - this.delay.value(now);
        // 不畫到還沒收到的 tick 之後；也不倒退超過一個 tick（時鐘修正）
        this.renderTick = Math.max(0, Math.min(rt, s.tick, ROUND_TICKS));
      }
    } else {
      this.renderTick = s.tick;
    }
    const rt = this.renderTick;
    if (this.inRoom) this.pollTrigger(now);

    const timedOut = this.predictor.update(now);
    if (timedOut > 0) {
      view.fizzle(this.aimAngle);
      this.hud.shakeBets();
      if (this.predictor.consecutiveTimeouts >= SUSPICIOUS_TIMEOUTS) {
        this.predictor.consecutiveTimeouts = 0;
        this.conn?.reconnectNow('連續沒有收到開火確認');
      }
    }
    this.mirror.pruneDisplay(rt - 1);

    const f = this.frame;
    f.renderTick = rt;
    f.now = now;
    f.dtMs = dtMs;
    f.mySeat = this.seat;
    f.aimAngle = this.aimAngle;
    for (let seat = 0; seat < SEATS; seat++) f.plateChips[seat] = this.shownChips(seat, rt);
    view.render(f);

    this.updateHud(rt);
    this.checkResult(rt, now);
    this.checkLowEnd(dtMs, now);
  }

  private updateHud(rt: number): void {
    const m = this.hudModel;
    const s = this.mirror.state;
    const log = this.mirror.log;
    const t = Math.max(0, Math.min(ROUND_TICKS, Math.floor(rt)));
    const tb = Math.max(0, t - 20);
    const have = log.havePrice[t] === 1;
    const haveB = log.havePrice[tb] === 1;
    for (let k = 0; k < NUM_KINDS; k++) {
      const p = have ? (log.prices[t * NUM_KINDS + k] ?? PRICE_ONE) : (s.prices[k] ?? PRICE_ONE);
      m.prices[k] = p;
      m.pricesBefore[k] = haveB ? (log.prices[tb * NUM_KINDS + k] ?? p) : p;
    }
    // 籌碼、庫存、分數和行情一樣取畫面時刻 rt 的值（lessons L-907）
    m.renderTick = rt;
    m.phase = s.phase;
    m.shownChips = this.shownChips(this.seat, rt);
    m.spendableChips = this.spendableChips();
    this.mirror.inventoryAt(this.seat, rt, m.inventory);
    m.score = m.shownChips + inventoryValue(m.inventory, m.prices); // 和畫面上的籌碼是同一個數
    m.bet = this.bet;
    m.rttMs = this.clockSync.rttMs;
    m.desync = this.mirror.desyncCount;
    m.news = this.mirror.lastNews;
    m.status = this.statusText;
    m.countdownLeftMs =
      s.phase === Phase.Countdown
        ? Math.max(0, COUNTDOWN_TICKS * TICK_MS - (this.deps.clock.now() - this.countdownAt))
        : -1;
    this.hud.update(m);
  }

  private checkResult(rt: number, now: number): void {
    if (this.result === null) return;
    switch (this.resultStage) {
      case 'none':
        // 等渲染時間軸走到 1800（或 3 秒沒有新的 Frame）再開始計時
        if (rt < ROUND_TICKS && now - this.lastFrameAt < 3000) return;
        this.enterResult('delay', now);
        return;
      case 'delay':
        if (now - this.resultStageAt < RESULT_DELAY_MS) return;
        this.enterResult('guarded', now);
        this.inRoom = false;
        this.lobbyLink.sync(); // 先關掉回大廳的確認框（框裡寫的是「看不到結算」），結算才露出來
        this.resultPanel.show(this.result, this.seat);
        return;
      case 'guarded':
        if (!resultReady(this.resultStageAt, now, this.held)) return;
        this.enterResult('open', now);
        this.resultPanel.arm();
        return;
      case 'open':
        return;
    }
  }

  private enterResult(stage: ResultStage, now: number): void {
    this.resultStage = stage;
    this.resultStageAt = now;
  }

  private checkLowEnd(dtMs: number, now: number): void {
    if (this.lowEndDone || !isPlayingPhase(this.mirror.state.phase)) return;
    if (this.lowEndStart === 0) {
      this.lowEndStart = now;
      this.lowEndFrames = 0;
      return;
    }
    this.lowEndFrames++;
    const span = now - this.lowEndStart;
    if (span < LOWEND_WINDOW_MS || dtMs <= 0) return;
    this.lowEndDone = true;
    const fps = (this.lowEndFrames * 1000) / span;
    if (fps >= LOWEND_FPS) return;
    log.info(`平均 FPS ${fps.toFixed(1)} < ${String(LOWEND_FPS)}，解析度降到 1、換 @0.5x 圖集`);
    if ((this.view?.app.renderer.resolution ?? 1) > 1) this.view?.setResolution(1);
    this.useLowResAssets();
  }

  /** 換 @0.5x 圖集（frontend §10）；載入失敗就留在 @1x，照樣能玩。 */
  useLowResAssets(): void {
    this.view?.useLowResAssets().catch((e: unknown) => {
      log.warn('換 @0.5x 圖集失敗，留在 @1x', e instanceof Error ? e.message : String(e));
    });
  }

  // ───────────── 驗牌 ─────────────

  runVerify(): readonly VerifyItem[] {
    const r = this.result;
    const w = this.welcome;
    if (r === null || w === null) return [];
    const items = verifyRound({
      seed: r.seed,
      seedCommit: w.seedCommit,
      mySeat: this.seat,
      log: this.mirror.log,
      result: r,
      finalState: this.finalState,
    });
    this.lastVerify = items;
    this.resultPanel.root.hidden = true;
    this.verifyPanel.show(items);
    return items;
  }

  // ───────────── 測試鉤子用 ─────────────

  connection(): Connection | null {
    return this.conn;
  }

  now(): number {
    return this.deps.clock.now();
  }
}
