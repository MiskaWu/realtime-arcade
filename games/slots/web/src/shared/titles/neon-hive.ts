// 第五款「霓虹蜂巢」：243 路加跨局收集條（D-2026-12-16-C-01）。資料見 games/slots/titles/neon-hive。
import type { TitleView } from '../domain';

/** 中間三輪相同（neon-hive 規格 §5.2）。 */
const MIDDLE = 'W B O F A K D D D J Q O A K B F J W Q O A K J B F O A K Q N';
const RTP96 = [
  'K F B Q O D D D A J K Q K F J O K A Q B K J Q F K O A K Q N',
  MIDDLE,
  MIDDLE,
  'W B O F A K D D D J W O A Q K B F J O A K W J B F O A Q K N',
  'B O F K A D D D Q J K O A B Q F J K O A Q J K B F O A K Q N',
];

export const NEON_HIVE: TitleView = {
  id: 'neon-hive',
  name: '霓虹蜂巢',
  reels: 5,
  rows: 3,
  symbols: [
    { id: 'WILD', code: 'W', name: '蜜蜂', kind: 'wild', pays: [0, 0, 0] },
    { id: 'NECTAR', code: 'N', name: '花蜜', kind: 'scatter', pays: [0, 0, 0] },
    { id: 'DRAGONFLY', code: 'D', name: '蜻蜓', kind: 'normal', pays: [15, 65, 280] },
    { id: 'BUTTERFLY', code: 'B', name: '蝴蝶', kind: 'normal', pays: [12, 42, 140] },
    { id: 'FIREFLY', code: 'F', name: '螢火蟲', kind: 'normal', pays: [8, 27, 80] },
    { id: 'FLOWER', code: 'O', name: '花', kind: 'normal', pays: [6, 16, 55] },
    { id: 'ACE', code: 'A', name: 'A', kind: 'normal', pays: [3, 8, 30] },
    { id: 'KING', code: 'K', name: 'K', kind: 'normal', pays: [3, 8, 25] },
    { id: 'QUEEN', code: 'Q', name: 'Q', kind: 'normal', pays: [2, 6, 20] },
    { id: 'JACK', code: 'J', name: 'J', kind: 'normal', pays: [2, 5, 15] },
  ],
  evaluation: { kind: 'ways', minCount: 3, units: 25 },
  strips: RTP96,
  versions: [{ id: 'rtp96', rtp: '1200377/1250000', strips: RTP96 }],
  /** 收集條（title.yaml 的 meter）：每顆花蜜存 8 倍線注，滿 19 格付出存量。 */
  feature: { kind: 'meter', symbol: 'NECTAR', cells: 19, value: 8 },
  /** 慶祝的門檻（總押注的倍數，game-rules §12.3 的表）；演出用，不影響機率與結算。 */
  fx: { big: 20, mega: 50, top: 200 },
  rules:
    '243 路：從最左邊起，連續 3 輪以上都有同一個符號就中獎，不看在哪一列。蜜蜂只出現在第 2 到 4 輪，可以代替花蜜以外的任何符號。' +
    '蜂巢：盤面上每一顆花蜜照這一局的線注存 8 倍進蜂巢、亮一格；滿 19 格就把存下的積分全部付給你，蜂巢歸零。' +
    '滿格那一局多出來的花蜜，值已經算在這次付出裡，不留到下一輪蜂巢。換線注、換種子、遊戲改版都不會清空蜂巢；' +
    '只有測試版更新、積分重設時，蜂巢跟著歸零。',
};
