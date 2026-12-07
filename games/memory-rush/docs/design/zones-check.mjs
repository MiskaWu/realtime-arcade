// 搶記憶體 HUD 分區表的參考算法與自我檢查（UX 線設計稿的證據，不是遊戲程式）。
// 用法：
//   node games/memory-rush/docs/design/zones-check.mjs                 正組全部要過，三個對照組各自要被抓到
//   node games/memory-rush/docs/design/zones-check.mjs --control=<名稱>  只跑一個對照組（預期結束碼 1）
// 依據：docs/decisions/2026-12-08-ux-001.md（四角分區）、layout-and-states.md §2。
// 分區尺寸、字級、間距、禁區半徑一律讀 theme-proposal.md 的 JSON（單一來源），本檔不重寫數字。
// 實作時由 FA 線把同一份分區表放進 games/memory-rush/web/src/ui/，L4 的重疊檢查讀同一份；本檔只證明規則本身在
// 各尺寸、各座位、有無瀏海安全區下都不重疊，而且檢查真的咬得到錯誤的版面。

import { readFileSync, realpathSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const HERE = dirname(fileURLToPath(import.meta.url));

export function loadTheme(file = join(HERE, 'theme-proposal.md')) {
  const md = readFileSync(file, 'utf8');
  const m = md.match(/```json\n([\s\S]*?)\n```/);
  if (!m) throw new Error(`讀不到主題提案的 JSON：${file}`);
  return JSON.parse(m[1]).game;
}

const THEME = loadTheme();
const Z = THEME.zone;
const FIELD = { w: 1600, h: 900 };
// 砲台中心（邏輯 px，已換成「自己在下方」的顯示座標），照 game-rules §4 的座位表。
const TURRET_X = { left: 400, right: 1200 };
const TURRET_Y = { bottom: 870, top: 30 };
const KEEP_OUT = Z.turretKeepOut; // 砲管 24×72、錨點 0.85，從中心往外約 61；加 3 的餘裕（裁決 UX-001 條件 2）
const GAP = Z.gap; // 元件之間、元件與視窗邊的最小間距（space.2）

const sizesOf = (t) => {
  const z = Z[t];
  return {
    disclaimer: z.disclaimer, conn: z.conn, commit: z.commit, countdown: z.countdown, plate: z.plate,
    panel: z.panel, panelMin: z.panelMinWidth, bets: z.bets, bannerH: z.bannerHeight, bannerMax: z.bannerMaxWidth,
  };
};

export const tierOf = (vw, vh) =>
  vh <= Z.phoneMaxHeight ? 'phone' : vw >= Z.largeMinViewport[0] && vh >= Z.largeMinViewport[1] ? 'large' : 'wide';

// 對照組：每一組是一個已知錯誤的版面，檢查一定要抓到。
export const CONTROLS = {
  'outer-plates': '名牌放回砲台外側（現況的畫法）',
  'short-panel': '左下面板比內容矮 8 px',
  'tight-gap': '右上的連線膠囊與承諾只隔 4 px',
};

export function layout(vw, vh, { ownSide = 'left', inset = 0, control = null } = {}) {
  const tier = tierOf(vw, vh);
  const S = sizesOf(tier);
  const F = THEME.font.hud[tier];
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
  const commitGap = control === 'tight-gap' ? 4 : GAP;
  hud.push(box('commit', R - S.commit[0], GAP + S.conn[1] + commitGap, S.commit));
  // 倒數：頂邊置中。
  hud.push(box('countdown', vw / 2 - S.countdown[0] / 2, GAP, S.countdown));
  // 左下：我的籌碼、分數＋行情庫存合併表，寬度取角落上限與預設寬的較小值。右下：押注。
  const panelMinH = 2 + 2 * F.pad + F.chips * 1.25 + 2 + F.label * 1.25 + 5 * (F.row + 4);
  const panelH = control === 'short-panel' ? Math.ceil(panelMinH) - 8 : S.panel[1];
  const panelW = Math.min(S.panel[0], cornerMax);
  hud.push({ ...box('panel', L, vh - GAP - panelH, [panelW, panelH]), minW: S.panelMin, minH: panelMinH });
  hud.push(box('bets', R - S.bets[0], vh - GAP - S.bets[1], S.bets));
  // 名牌：砲台朝場地中央那一側，避開禁區；上下貼著場地邊（場地有上下黑邊時不會飄進黑邊）。
  const plateTop = Math.max(GAP, fy(0) + 4);
  const plateBottom = Math.min(vh - GAP, fy(FIELD.h) - 4) - S.plate[1];
  for (const side of ['left', 'right']) {
    for (const edge of ['bottom', 'top']) {
      const cx = fx(TURRET_X[side]);
      const off = KEEP_OUT * s + GAP;
      const inward = side === 'left' ? cx + off : cx - off - S.plate[0];
      const outward = side === 'left' ? cx - off - S.plate[0] : cx + off;
      const x = control === 'outer-plates' ? outward : inward;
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
  if (commit.y - (conn.y + conn.h) < GAP - 0.01) problems.push(`連線膠囊與承諾的間距小於 ${GAP}`);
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

export const VIEWPORTS = [
  [844, 390, [0, 47]],
  [915, 412, [0, 47]],
  [1024, 768, [0]],
  [1280, 720, [0]],
  [1920, 1080, [0]],
];

export function* combos() {
  for (const [vw, vh, insets] of VIEWPORTS) {
    for (const inset of insets) {
      for (const ownSide of ['left', 'right']) yield { vw, vh, inset, ownSide };
    }
  }
}

// 跑一組（正組 control = null，或某個對照組），回傳檢查了幾種組合、幾種有問題。
export function run(control, log = () => {}) {
  let n = 0;
  let bad = 0;
  for (const { vw, vh, inset, ownSide } of combos()) {
    n++;
    const r = check(vw, vh, { ownSide, inset, control });
    const ok = r.problems.length === 0;
    if (!ok) bad++;
    log(
      `${`${vw}×${vh}`.padEnd(11)} ${r.tier.padEnd(6)} ${String(inset).padStart(4)}   ${ownSide === 'left' ? '左下' : '右下'}  ${r.s.toFixed(3)}  ${r.cornerMax.toFixed(0).padStart(6)}   ${r.cornerMaxR.toFixed(0).padStart(6)}   ${ok ? '不重疊' : r.problems.join('；')}`,
    );
  }
  return { n, bad };
}

function main(argv) {
  const only = argv.find((a) => a.startsWith('--control='))?.slice('--control='.length);
  if (only !== undefined) {
    if (!CONTROLS[only]) {
      console.log(`不認得的對照組「${only}」；可用：${Object.keys(CONTROLS).join('、')}`);
      return 2;
    }
    console.log(`對照組 ${only}：${CONTROLS[only]}`);
    const { n, bad } = run(only, console.log);
    console.log(`已檢查 ${n} 組，${bad} 組有問題`);
    return n > 0 && bad > 0 ? 1 : 0;
  }

  let failed = false;
  console.log('正組');
  console.log('視窗        尺寸組 安全區 自己  比例   左角上限 右角上限 結果');
  const pos = run(null, console.log);
  if (pos.n === 0) {
    console.log('已檢查 0 組：檢查沒有跑到任何組合，視為失敗');
    failed = true;
  } else if (pos.bad > 0) {
    console.log(`正組失敗：${pos.bad}／${pos.n} 種組合有問題`);
    failed = true;
  } else {
    console.log(`正組通過：${pos.n} 種組合都不重疊、不超出安全區、內容裝得下`);
  }

  console.log('\n對照組（每一組都必須被抓到）');
  for (const [name, desc] of Object.entries(CONTROLS)) {
    let first = '';
    const { n, bad } = run(name, (line) => {
      if (!first && !line.endsWith('不重疊')) first = line.replace(/\s+/g, ' ');
    });
    if (n === 0 || bad === 0) {
      console.log(`  ${name}（${desc}）：沒有被抓到，檢查失去作用`);
      failed = true;
    } else {
      console.log(`  ${name}（${desc}）：${bad}／${n} 組被抓到，例如 ${first}`);
    }
  }

  const total = pos.n + Object.keys(CONTROLS).length * pos.n;
  console.log(`\n已檢查 ${total} 組（正組 ${pos.n}、對照組 ${Object.keys(CONTROLS).length} × ${pos.n}）`);
  console.log(failed ? '有檢查沒過' : '全部通過：正組不重疊，三個對照組都被抓到');
  return failed ? 1 : 0;
}

// 直接執行時才跑（被 import 時不跑）。用真實路徑比對，路徑含空白或經過符號連結時也成立。
// 判斷不了（realpath 丟例外）時不能默默略過：那會沒有任何輸出、結束碼 0，看起來像通過。
export function isDirectRun(metaUrl, argv1 = process.argv[1]) {
  if (!argv1) return false; // node -e、REPL 等沒有腳本路徑的情況只可能是被 import
  try {
    return realpathSync(fileURLToPath(metaUrl)) === realpathSync(argv1);
  } catch (err) {
    console.error(`無法判斷 ${fileURLToPath(metaUrl)} 是不是直接執行（${err.message}），當作檢查失敗`);
    process.exit(1);
  }
}

if (isDirectRun(import.meta.url)) process.exit(main(process.argv.slice(2)));
