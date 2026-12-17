// 第二款「霓虹礦坑」：243 路，純路數（D-2026-12-09-S2-01 的退路）。資料見 games/slots/titles/neon-quarry。
import type { TitleView } from '../domain';

const MIDDLE = 'W R B E A K D D D J Q B A K R E J W Q B A K J R E B A K Q J';
/** 三個版本只差第 1 輪（neon-quarry §5.2）。 */
const REST = [
  MIDDLE,
  MIDDLE,
  'W R B E A K D D D J W B A Q K R E J B A K W J R E B A Q K J',
  'R B E K A D D D Q J K B A R Q E J K B A Q J K R E B A K Q J',
];
const RTP96 = ['K E R Q B D D D A J K Q K E J B K A Q R K J Q E K B A K Q J', ...REST];

export const NEON_QUARRY: TitleView = {
  id: 'neon-quarry',
  name: '霓虹礦坑',
  reels: 5,
  rows: 3,
  symbols: [
    { id: 'WILD', code: 'W', name: '礦燈', kind: 'wild', pays: [0, 0, 0] },
    { id: 'DIAMOND', code: 'D', name: '鑽石', kind: 'normal', pays: [20, 75, 300] },
    { id: 'RUBY', code: 'R', name: '紅寶石', kind: 'normal', pays: [15, 45, 150] },
    { id: 'EMERALD', code: 'E', name: '祖母綠', kind: 'normal', pays: [10, 30, 90] },
    { id: 'SAPPHIRE', code: 'B', name: '藍寶石', kind: 'normal', pays: [8, 20, 60] },
    { id: 'ACE', code: 'A', name: 'A', kind: 'normal', pays: [4, 10, 40] },
    { id: 'KING', code: 'K', name: 'K', kind: 'normal', pays: [4, 9, 30] },
    { id: 'QUEEN', code: 'Q', name: 'Q', kind: 'normal', pays: [3, 8, 25] },
    { id: 'JACK', code: 'J', name: 'J', kind: 'normal', pays: [2, 6, 20] },
  ],
  evaluation: { kind: 'ways', minCount: 3, units: 25 },
  strips: RTP96,
  versions: [
    { id: 'rtp96', rtp: '300001/312500', strips: RTP96 },
    {
      id: 'rtp94',
      rtp: '587513/625000',
      strips: ['K E R Q B D D D A J K Q K E J B J A Q R K J Q E K B J K Q J', ...REST],
    },
    {
      id: 'rtp92',
      rtp: '57499/62500',
      strips: ['K Q R Q B D D D A Q K Q K E J B J A Q R K J Q B K B J K Q J', ...REST],
    },
  ],
  /** 慶祝的門檻（總押注的倍數，game-rules §12.3 的表）；演出用，不影響機率與結算。 */
  fx: { big: 20, mega: 50, top: 200 },
  rules:
    '243 路：從最左邊起，連續 3 輪以上都有同一個符號就中獎，不看在哪一列。礦燈只出現在中間三輪，可以代替任何符號。每一輪有幾個，路數就乘幾：例如前三輪各有 1、2、1 個鑽石，是 2 路，贏 2 倍的賠付。鑽石在每一輪都是三格一面牆，五輪都停在牆上是 243 路。',
};
