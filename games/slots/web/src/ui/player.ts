// 追加流程播放的介面（game-rules §12.5、§12.6、§12.7）：主畫面只認這個介面，每一種流程一個實作，註冊表在 ui/feature.ts。
// 流程分兩類，由 takeover 宣告，主畫面照它分兩條、不認個別流程：
// - 接管（takeover: true，鎖定重轉、連消）：播放層蓋在轉輪上，主鍵換成「快停」、次要鍵「略過全部」、押注停用；
//   結果的標籤與提示行由流程寫，基本局的贏分不在轉輪上標。
// - 停輪後的短演出（takeover: false，收集條）：主鍵停用到演出結束，結果照一般的局呈現（亮基本局的贏分、從 0 數、
//   輪播），流程只補贏分的標籤與多一行提示。
// 兩類都是播完才送這一局的 Ack。
import type { Round } from '../shared/domain';
import type { State } from '../state/game';

/** 常駐在主畫面的一塊（收集條）：主畫面放進轉輪旁自己的格子（版面多一格，main 加上 .side），每次畫面更新交給它。 */
export interface SidePanel {
  readonly el: HTMLElement;
  render(s: State, before: State | null): void;
}

export interface FeatureHooks {
  /** 一步播完：贏分面板的大字（整局累計，積分）、提示行；flash 是提示行要閃一下（鎖定重轉補回次數）。 */
  step(total: number, why: string, flash: boolean): void;
  done(): void;
}

interface Common {
  /** 蓋在轉輪上的那一層。 */
  readonly el: HTMLElement;
  /** 放在贏分面板裡常駐、隨播放更新的元件（例如倍數）；沒有是 null。 */
  readonly panel: HTMLElement | null;
  /** 常駐在主畫面的一塊；沒有是 null。 */
  readonly side: SidePanel | null;
  /** 這一局要不要播。 */
  plays(r: Round): boolean;
  play(r: Round, hooks: FeatureHooks): void;
  /** 不播，直接畫出最後的結果（補看、重連後帶回的局）。 */
  show(r: Round): void;
  clear(): void;
  /** 贏分面板的標籤；final 是播完之後。null 用一般的局的標籤。 */
  label(r: Round, final: boolean): string | null;
  /** 播完之後的提示行：接管的流程是整行；短演出是接在一般的局的提示後面的一行，沒有是空字串。 */
  endText(r: Round): string;
  /** 說明頁的圖解。 */
  help(lineBet: number, units: number): string;
}

/** 接管主鍵的流程（鎖定重轉、連消）。 */
export interface TakeoverPlayer extends Common {
  readonly takeover: true;
  /** 開始播放時主鍵換成快停，這段時間不收輸入（§16）。 */
  readonly lockMs: number;
  /** 播完或略過之後，結果先留在畫面上才收下一局（§16）。 */
  readonly afterMs: number;
  /** 播放中押注那一格寫的原因。 */
  readonly betLock: string;
  /** 只讓這一步提早結束，下一步照常播。 */
  quickStop(): void;
  /** 直接顯示最後的結果，演出結束（會呼叫 done）。 */
  skip(): void;
}

/** 停輪後的短演出（收集條）：不換主鍵、不收輸入，演完呼叫 done。 */
export interface CuePlayer extends Common {
  readonly takeover: false;
}

export type FeaturePlayer = TakeoverPlayer | CuePlayer;
