// 醞釀（game-rules §12.2）：第 1 到第 4 輪都停好、還差的觸發符號第 5 輪補得滿時，第 5 輪晚停一段。
// 判斷只用前 4 輪的盤面與公開的輪帶，不看第 5 輪停在哪裡：補滿或沒補滿都照樣演，不是抽完結果再挑一種輸法（GLI-11 v2.0 §4.3.1(b)）。
import type { TitleView } from '../shared/domain';

/** 第 5 輪的輪帶上，任何一個 rows 格的窗口最多看得到幾個 code（輪帶頭尾相接）。 */
function reach(strip: string, code: string, rows: number): number {
  const cells = strip.split(' ');
  let best = 0;
  for (let top = 0; top < cells.length; top++) {
    let n = 0;
    for (let r = 0; r < rows; r++) if (cells[(top + r) % cells.length] === code) n++;
    best = Math.max(best, n);
  }
  return best;
}

/** 這一局的第 5 輪要不要醞釀；只有「盤面上幾顆就觸發」的追加流程（鎖定重轉）有。 */
export function teaseLast(t: TitleView, versionId: string, window: readonly string[]): boolean {
  const f = t.feature;
  if (f?.kind !== 'hold-respin') return false;
  const code = t.symbols.find((s) => s.id === f.symbol)?.code;
  const strips = t.versions.find((v) => v.id === versionId)?.strips ?? t.strips;
  const last = strips[t.reels - 1];
  if (code === undefined || last === undefined) return false;
  const shown = window.slice(0, (t.reels - 1) * t.rows).filter((id) => id === f.symbol).length;
  return shown < f.trigger && shown + reach(last, code, t.rows) >= f.trigger;
}
