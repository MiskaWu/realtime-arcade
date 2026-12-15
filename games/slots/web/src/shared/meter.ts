// 跨局收集條（game-rules §9.4、§12.7）：哪一款有收集條、參數是什麼。
// 共用播放介面（TitleView.feature 依 kind 分的聯集）合併後，參數改放進款式資料的 feature，這張表就拿掉。
import type { MeterParams, TitleView } from './domain';
import { NEON_HIVE_METER } from './titles/neon-hive';

const METERS: Readonly<Record<string, MeterParams>> = {
  'neon-hive': NEON_HIVE_METER,
};

/** 這一款的收集條參數；沒有收集條是 null。 */
export function meterOf(t: Pick<TitleView, 'id'>): MeterParams | null {
  return METERS[t.id] ?? null;
}
