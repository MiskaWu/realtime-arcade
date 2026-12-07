// 搶記憶體 HUD 分區表的參考算法與自我檢查（UX 線設計稿的證據，不是遊戲程式）。
// 用法：node games/memory-rush/docs/design/zones-check.mjs
// 依據：docs/decisions/2026-12-08-ux-001.md（四角分區）、layout-and-states.md §2。
// 實作時由 FA 線把同一份分區表放進 games/memory-rush/web/src/ui/，L4 的重疊檢查讀同一份；本檔只證明規則本身在
// 各尺寸、各座位、有無瀏海安全區下都不重疊。

const FIELD = { w: 1600, h: 900 };
// 砲台中心（邏輯 px，已換成「自己在下方」的顯示座標）。左右位置依座位而定。
const TURRET_X = { left: 400, right: 1200 };
const TURRET_Y = { bottom: 870, top: 30 };
// 砲台禁區半徑：砲管 24×72、錨點 0.85，從中心往外約 61；加 3 的餘裕（裁決 UX-001 條件 2）。
const KEEP_OUT = 64;
const GAP = 8; // 元件之間、元件與視窗邊的最小間距（space.2）

// 三組尺寸：手機橫向（視窗高 ≤ 480）、大螢幕（寬 ≥ 1600 且高 ≥ 1000）與其他。單位 CSS px。
const SIZES = {
  phone: {
    disclaimer: [120, 44], conn: [116, 44], commit: [116, 44], countdown: [64, 32],
    plate: [96, 36], panel: [144, 160], panelMin: 136, bets: [148, 44], bannerH: 36, bannerMax: 340,
  },
  wide: {
    disclaimer: [132, 44], conn: [132, 44], commit: [132, 44], countdown: [96, 44],
    plate: [140, 48], panel: [204, 208], panelMin: 180, bets: [172, 52], bannerH: 44, bannerMax: 520,
  },
  large: {
    disclaimer: [176, 52], conn: [176, 52], commit: [190, 52], countdown: [150, 64],
    plate: [200, 56], panel: [272, 264], panelMin: 240, bets: [228, 64], bannerH: 56, bannerMax: 720,
  },
};
// 字級（CSS px，layout-and-states.md §4）。內容高度檢查用：面板 = 外框 2 + 上下內距 + 籌碼列（籌碼字 × 1.25）+ 2 + 分數列（標註字 × 1.25）+ 5 列 ×（列高 + 4）；
// 名牌 = 外框 4 + 名稱列（標註字 × 1.2）+ 籌碼列（分數字 × 1.2）。
const FONTS = {
  phone: { chips: 16, score: 14, label: 12, row: 17, pad: 6 },
  wide: { chips: 20, score: 16, label: 14, row: 23, pad: 12 },
  large: { chips: 26, score: 20, label: 18, row: 30, pad: 14 },
};
export const tierOf = (vw, vh) => (vh <= 480 ? 'phone' : vw >= 1600 && vh >= 1000 ? 'large' : 'wide');

export function layout(vw, vh, { ownSide = 'left', inset = 0 } = {}) {
  const tier = tierOf(vw, vh);
  const S = SIZES[tier];
  const F = FONTS[tier];
  const s = Math.min(vw / FIELD.w, vh / FIELD.h);
  const fw = FIELD.w * s;
  const fh = FIELD.h * s;
  const ox = (vw - fw) / 2;
  const oy = (vh - fh) / 2;
  const L = Math.max(GAP, inset + GAP); // 左右安全區
  const R = vw - L;
  const fx = (x) => ox + x * s;
  const fy = (y) => oy + y * s;
  const box = (id, x, y, [w, h]) => ({ id, x, y, w, h });

  // 四個砲台的禁區（圓的外接正方形，保守）。
  const turrets = [];
  for (const side of ['left', 'right']) {
    for (const edge of ['bottom', 'top']) {
      const cx = fx(TURRET_X[side]);
      const cy = fy(TURRET_Y[edge]);
      const r = KEEP_OUT * s;
      const own = edge === 'bottom' && side === ownSide;
      turrets.push({ id: `turret-${edge}-${side}${own ? '-own' : ''}`, x: cx - r, y: cy - r, w: 2 * r, h: 2 * r, keepOut: true });
    }
  }

  // 角落分區的寬度上限：視窗邊到最近砲台禁區外緣，再減 GAP。
  const cornerMax = fx(TURRET_X.left - KEEP_OUT) - GAP - L;
  const cornerMaxR = R - (fx(TURRET_X.right + KEEP_OUT) + GAP);

  const hud = [];
  // 左上：純積分聲明。右上：連線膠囊，下面一行承諾。
  hud.push(box('disclaimer', L, GAP, S.disclaimer));
  hud.push(box('conn', R - S.conn[0], GAP, S.conn));
  hud.push(box('commit', R - S.commit[0], GAP + S.conn[1] + GAP, S.commit));
  // 倒數：頂邊置中。
  hud.push(box('countdown', vw / 2 - S.countdown[0] / 2, GAP, S.countdown));
  // 左下：我的籌碼、分數＋行情庫存合併表，寬度取角落上限與預設寬的較小值。右下：押注。
  const panelW = Math.min(S.panel[0], cornerMax);
  hud.push({ ...box('panel', L, vh - GAP - S.panel[1], [panelW, S.panel[1]]), minW: S.panelMin, minH: 2 + 2 * F.pad + F.chips * 1.25 + 2 + F.label * 1.25 + 5 * (F.row + 4) });
  hud.push(box('bets', R - S.bets[0], vh - GAP - S.bets[1], S.bets));
  // 名牌：砲台朝場地中央那一側，避開禁區；上下貼著場地邊（場地有上下黑邊時不會飄進黑邊）。
  const plateTop = Math.max(GAP, fy(0) + 4);
  const plateBottom = Math.min(vh - GAP, fy(FIELD.h) - 4) - S.plate[1];
  for (const side of ['left', 'right']) {
    for (const edge of ['bottom', 'top']) {
      const cx = fx(TURRET_X[side]);
      const off = KEEP_OUT * s + GAP;
      const x = side === 'left' ? cx + off : cx - off - S.plate[0];
      hud.push({ ...box(`plate-${edge}-${side}`, x, edge === 'bottom' ? plateBottom : plateTop, S.plate), minH: 4 + (F.label + F.score) * 1.2 });
    }
  }
  // 提示條：置中，排在倒數、上方名牌、上方砲台禁區三者最低的那條線之下；寬度不超過場地一半。
  const bw = Math.min(S.bannerMax, fw * 0.5);
  const by = Math.max(GAP + S.countdown[1], plateTop + S.plate[1], fy(TURRET_Y.top + KEEP_OUT)) + 6;
  hud.push(box('banner', vw / 2 - bw / 2, by, [bw, S.bannerH]));
  return { tier, s, field: { x: ox, y: oy, w: fw, h: fh }, cornerMax, cornerMaxR, turrets, hud, safe: { L, R } };
}

const hit = (a, b) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

export function check(vw, vh, opts) {
  const r = layout(vw, vh, opts);
  const problems = [];
  const all = [...r.hud, ...r.turrets];
  for (let i = 0; i < all.length; i++) {
    for (let j = i + 1; j < all.length; j++) {
      if (all[i].keepOut && all[j].keepOut) continue;
      if (hit(all[i], all[j])) problems.push(`${all[i].id} 與 ${all[j].id} 重疊`);
    }
  }
  for (const b of r.hud) {
    if (b.x < r.safe.L - 0.01 || b.x + b.w > r.safe.R + 0.01 || b.y < 0 || b.y + b.h > vh) problems.push(`${b.id} 超出安全區`);
  }
  for (const b of r.hud) {
    if (b.minW && b.w < b.minW) problems.push(`${b.id} 只剩 ${b.w.toFixed(0)} 寬，放不下內容（至少 ${b.minW}）`);
    if (b.minH && b.h < b.minH) problems.push(`${b.id} 高 ${b.h}，內容要 ${b.minH.toFixed(0)}`);
  }
  // 相鄰的觸控目標至少隔 GAP（右上的連線膠囊與承諾上下相鄰）。
  const conn = r.hud.find((h) => h.id === 'conn');
  const commit = r.hud.find((h) => h.id === 'commit');
  if (commit.y - (conn.y + conn.h) < GAP - 0.01) problems.push('連線膠囊與承諾的間距小於 8');
  for (const id of ['panel', 'disclaimer']) {
    const b = r.hud.find((h) => h.id === id);
    if (b.w > r.cornerMax + 0.01) problems.push(`${id} 寬 ${b.w} 超過左側角落上限 ${r.cornerMax.toFixed(0)}`);
  }
  for (const id of ['bets', 'conn', 'commit']) {
    const b = r.hud.find((h) => h.id === id);
    if (b.w > r.cornerMaxR + 0.01) problems.push(`${id} 寬 ${b.w} 超過右側角落上限 ${r.cornerMaxR.toFixed(0)}`);
  }
  return { ...r, problems };
}

const VIEWPORTS = [
  [844, 390, [0, 47]],
  [915, 412, [0, 47]],
  [1024, 768, [0]],
  [1280, 720, [0]],
  [1920, 1080, [0]],
];

if (import.meta.url === `file://${process.argv[1]}`) {
  let bad = 0;
  let n = 0;
  console.log('視窗        尺寸組 安全區 自己  比例   左角上限 右角上限 結果');
  for (const [vw, vh, insets] of VIEWPORTS) {
    for (const inset of insets) {
      for (const ownSide of ['left', 'right']) {
        n++;
        const r = check(vw, vh, { ownSide, inset });
        const ok = r.problems.length === 0;
        if (!ok) bad++;
        console.log(
          `${`${vw}×${vh}`.padEnd(11)} ${r.tier.padEnd(6)} ${String(inset).padStart(4)}   ${ownSide === 'left' ? '左下' : '右下'}  ${r.s.toFixed(3)}  ${r.cornerMax.toFixed(0).padStart(6)}   ${r.cornerMaxR.toFixed(0).padStart(6)}   ${ok ? '不重疊' : r.problems.join('；')}`,
        );
      }
    }
  }
  console.log(bad === 0 ? `全部通過：${n} 種組合都不重疊、不超出安全區、內容裝得下` : `${bad}／${n} 種組合有問題`);
  process.exit(bad === 0 ? 0 : 1);
}
