// 第三款「霓虹晶洞」：243 路加鎖定重轉（D-2026-12-15-S2-01）。資料見 games/slots/titles/neon-geode。
import type { TitleView } from '../domain';

/** 只有一個版本（D-2026-12-15-S2-01）。RTP 是 title.yaml 宣告的精確分數（neon-geode 規格 §6）。 */
const RTP96 = [
  'K C B C S F F F A J K Q K M J S C A C B K J Q M K S A K Q J',
  'W B S M A K F F F C Q C A K B M J W Q C A C J B M S A K Q J',
  'W B C M C K F F F J Q S A K B M J W C S C K J B M S A K Q J',
  'W B S C A C F F F J W S A Q K B M J S A K W J B M S A C K C',
  'B S C K C F F F Q J K S A B Q M J K S A Q J K B M S C K C J',
];
const RTP96_RATIO =
  '46572523749646129397576768036841729291024355198523485050276083141637398542922463534431541491208600465036613481643313374490032067635252093250874250643/48517860610181759186034271091125662046056085274765743839274541135195659576031309369812552824248620431856549906602865566391481311465801745694720000000';

export const NEON_GEODE: TitleView = {
  id: 'neon-geode',
  name: '霓虹晶洞',
  reels: 5,
  rows: 3,
  symbols: [
    { id: 'WILD', code: 'W', name: '晶洞', kind: 'wild', pays: [0, 0, 0] },
    { id: 'CLUSTER', code: 'C', name: '晶簇', kind: 'scatter', pays: [0, 0, 0] },
    { id: 'FOSSIL', code: 'F', name: '菊石', kind: 'normal', pays: [20, 60, 250] },
    { id: 'BAT', code: 'B', name: '蝙蝠', kind: 'normal', pays: [15, 40, 120] },
    { id: 'MUSHROOM', code: 'M', name: '螢光菇', kind: 'normal', pays: [10, 25, 75] },
    { id: 'STALACTITE', code: 'S', name: '鐘乳石', kind: 'normal', pays: [8, 15, 50] },
    { id: 'ACE', code: 'A', name: 'A', kind: 'normal', pays: [4, 8, 30] },
    { id: 'KING', code: 'K', name: 'K', kind: 'normal', pays: [3, 8, 25] },
    { id: 'QUEEN', code: 'Q', name: 'Q', kind: 'normal', pays: [3, 6, 20] },
    { id: 'JACK', code: 'J', name: 'J', kind: 'normal', pays: [2, 5, 15] },
  ],
  evaluation: { kind: 'ways', minCount: 3, units: 25 },
  strips: RTP96,
  versions: [{ id: 'rtp96', rtp: RTP96_RATIO, strips: RTP96 }],
  feature: {
    kind: 'hold-respin',
    symbol: 'CLUSTER',
    trigger: 6,
    respins: 3,
    odds: '1/12',
    values: [1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 4, 5, 8],
    full: 120,
  },
  /** 慶祝的門檻（總押注的倍數，game-rules §12.3 的表）；演出用，不影響機率與結算。 */
  fx: { big: 40, mega: 75, top: 200, cutin: 'mega' },
  rules:
    '243 路：從最左邊起，連續 3 輪以上都有同一個符號就中獎，不看在哪一列。晶洞只出現在第 2 到 4 輪，可以代替晶簇以外的任何符號。' +
    '鎖定重轉：盤面上 6 顆以上晶簇就觸發，晶簇鎖住並各自寫上值多少積分，其他格重轉 3 次。每一次重轉，每個空格都有 1/12 的機會出一顆新晶簇；出了新的，次數補回 3。次數用完或 15 格全滿就結束，收下所有晶簇的積分；15 格全滿再加 120 倍總押注的滿盤獎。重轉不用再按，也不另外扣分。',
};
