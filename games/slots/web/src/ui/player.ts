// 追加流程播放的介面（game-rules §12.5）：主畫面只認這個介面，每一種流程一個實作（目前是 ui/hold.ts），
// 註冊表在 ui/feature.ts。主畫面負責共同的部分：主鍵換成「快停」、次要鍵「略過全部」、押注停用、播完才送 Ack；
// 流程只管自己蓋在轉輪上的那一層與文字。
import type { Round } from '../shared/domain';

export interface FeatureHooks {
  /** 一步播完：贏分面板的大字（整局累計，積分）、提示行；flash 是提示行要閃一下（鎖定重轉補回次數）。 */
  step(total: number, why: string, flash: boolean): void;
  done(): void;
}

export interface FeaturePlayer {
  /** 蓋在轉輪上的那一層。 */
  readonly el: HTMLElement;
  /** 放在贏分面板裡常駐、隨播放更新的元件（例如倍數）；沒有是 null。 */
  readonly panel: HTMLElement | null;
  /** 開始播放時主鍵換成快停，這段時間不收輸入（§16）。 */
  readonly lockMs: number;
  /** 播完或略過之後，結果先留在畫面上才收下一局（§16）。 */
  readonly afterMs: number;
  /** 播放中押注那一格寫的原因。 */
  readonly betLock: string;
  /** 這一局要不要播。 */
  plays(r: Round): boolean;
  play(r: Round, hooks: FeatureHooks): void;
  /** 只讓這一步提早結束，下一步照常播。 */
  quickStop(): void;
  /** 直接顯示最後的結果，演出結束（會呼叫 done）。 */
  skip(): void;
  /** 不播，直接畫出最後的結果（補看、重連後帶回的局）。 */
  show(r: Round): void;
  clear(): void;
  /** 贏分面板的標籤；final 是播完之後。 */
  label(r: Round, final: boolean): string;
  /** 播完之後的提示行。 */
  endText(r: Round): string;
  /** 說明頁的圖解。 */
  help(lineBet: number, units: number): string;
}
