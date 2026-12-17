// 第四款「霓虹冰川」：243 路加連消與倍數軌（D-2026-12-16-S2-01）。資料見 games/slots/titles/neon-glacier。
import type { TitleView } from '../domain';

/** 只有一個版本（D-2026-12-16-S2-01）。RTP 是 title.yaml 宣告的精確分數（neon-glacier 規格 §6）。 */
const RTP96 = [
  'K I P I F S S S A I K Q K X J F I A I P K J Q X K F A I Q J',
  'W P F X A K S S S I Q I A I P X J W Q I A I J P X F I K Q J',
  'W P I X I K S S S J Q F A K P I J W I F I K J P X F A I Q J',
  'W P F I A I S S S J W F I Q K P X J F A K W J P I F A I K I',
  'P F I K I S S S Q J I F A P Q X J K F A Q J I P X F I K I J',
];

export const NEON_GLACIER: TitleView = {
  id: 'neon-glacier',
  name: '霓虹冰川',
  reels: 5,
  rows: 3,
  symbols: [
    { id: 'WILD', code: 'W', name: '冰晶', kind: 'wild', pays: [0, 0, 0] },
    { id: 'STAR', code: 'S', name: '北極星', kind: 'normal', pays: [24, 90, 360] },
    { id: 'PENGUIN', code: 'P', name: '企鵝', kind: 'normal', pays: [18, 54, 190] },
    { id: 'AXE', code: 'X', name: '冰斧', kind: 'normal', pays: [12, 36, 108] },
    { id: 'FLAKE', code: 'F', name: '雪花', kind: 'normal', pays: [10, 24, 72] },
    { id: 'ACE', code: 'A', name: 'A', kind: 'normal', pays: [5, 12, 48] },
    { id: 'KING', code: 'K', name: 'K', kind: 'normal', pays: [5, 11, 36] },
    { id: 'QUEEN', code: 'Q', name: 'Q', kind: 'normal', pays: [4, 10, 30] },
    { id: 'JACK', code: 'J', name: 'J', kind: 'normal', pays: [3, 7, 24] },
    { id: 'ICE', code: 'I', name: '冰塊', kind: 'normal', pays: [0, 0, 0] },
  ],
  evaluation: { kind: 'ways', minCount: 3, units: 25 },
  strips: RTP96,
  versions: [{ id: 'rtp96', rtp: '194395337/202500000', strips: RTP96 }],
  feature: { kind: 'cascade', ladder: [1, 2, 3, 5, 8], maxDrops: 50 },
  /** 慶祝的門檻（總押注的倍數，game-rules §12.3 的表）；演出用，不影響機率與結算。 */
  fx: { big: 30, mega: 75, top: 250 },
  rules:
    '243 路：從最左邊起，連續 3 輪以上都有同一個符號就中獎，不看在哪一列。冰晶只出現在第 2 到 4 輪，可以代替任何會賠的符號；冰塊不賠，也不會消除。' +
    '連消：中獎的符號消失，同一輪上面的往下掉，空位由上方補入新的符號，再判一次。每掉一次，倍數軌往右一格：×1、×2、×3、×5，第 4 次起都是 ×8。不再中獎就結束；最多掉 50 次，第 50 次照樣付錢、不再消除。連消不用再按，也不另外扣分。',
};
