// 第一款「霓虹果園」：10 條固定線。資料見 games/slots/titles/neon-orchard。
import type { TitleView } from '../domain';

const MIDDLE = 'W 7 B L P G M C L C P G B L M C P 7 L G C P B L M C G P L C';
const RTP96 = [
  'B W 7 M L G P C L B M C G P L C B 7 M L G P C L B M G P L C',
  MIDDLE,
  MIDDLE,
  MIDDLE,
  'W B P L M C G 7 P L B C P L M G W C B P L P C L M B G P L C',
];

export const NEON_ORCHARD: TitleView = {
  id: 'neon-orchard',
  name: '霓虹果園',
  reels: 5,
  rows: 3,
  symbols: [
    { id: 'WILD', code: 'W', name: '百搭星', kind: 'wild', pays: [50, 250, 1000] },
    { id: 'SEVEN', code: '7', name: '七', kind: 'normal', pays: [50, 200, 1000] },
    { id: 'BELL', code: 'B', name: '鈴鐺', kind: 'normal', pays: [30, 120, 500] },
    { id: 'MELON', code: 'M', name: '西瓜', kind: 'normal', pays: [25, 80, 300] },
    { id: 'GRAPE', code: 'G', name: '葡萄', kind: 'normal', pays: [15, 50, 150] },
    { id: 'PLUM', code: 'P', name: '李子', kind: 'normal', pays: [12, 40, 120] },
    { id: 'LEMON', code: 'L', name: '檸檬', kind: 'normal', pays: [10, 25, 100] },
    { id: 'CHERRY', code: 'C', name: '櫻桃', kind: 'normal', pays: [8, 20, 60] },
  ],
  evaluation: {
    kind: 'lines',
    minCount: 3,
    lines: [
      [1, 1, 1, 1, 1],
      [0, 0, 0, 0, 0],
      [2, 2, 2, 2, 2],
      [0, 1, 2, 1, 0],
      [2, 1, 0, 1, 2],
      [1, 0, 0, 0, 1],
      [1, 2, 2, 2, 1],
      [0, 0, 1, 2, 2],
      [2, 2, 1, 0, 0],
      [0, 1, 1, 1, 0],
    ],
  },
  strips: RTP96,
  versions: [
    { id: 'rtp96', rtp: '24/25', strips: RTP96 },
    {
      id: 'rtp94',
      rtp: '47/50',
      strips: [
        'G W 7 L C P M L G C B L M G P C L 7 M G B C L M P G L C M B',
        MIDDLE,
        MIDDLE,
        MIDDLE,
        'W C P G L M C 7 B P L G C P L C W B G C M P L B C G P L C B',
      ],
    },
    {
      id: 'rtp92',
      rtp: '23/25',
      strips: [
        'L W 7 G C M P G L C M G C B P L G 7 M C P G L C M G C B P M',
        MIDDLE,
        MIDDLE,
        MIDDLE,
        'W B P C G L M 7 C P C G B P L C W P C G L M C B P C G P L C',
      ],
    },
  ],
  /** 慶祝的門檻（總押注的倍數，game-rules §12.3 的表）；演出用，不影響機率與結算。 */
  fx: { big: 20, mega: 40, top: 75 },
  rules:
    '從最左邊起，同一條線上連續 3 個以上相同就中獎。百搭星可以代替任何符號。10 條線都算，每條線只付最高的一組。',
};
