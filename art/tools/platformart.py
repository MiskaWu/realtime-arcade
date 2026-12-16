"""平台頁面（大廳、營運後台、GM 後台）的素材後製（platform/web/ui-kit/design/art-direction.md §2、§9）。

檔名不叫 platform.py：會蓋掉標準庫的 platform 模組（numpy、uuid 都會 import 它）。

三段：
  extract  從 easel 原圖（art/<素材>/v<N>.png，只在擁有者本機）裁成準確比例、縮到 source 尺寸，
           存成 art/platform/source/<名稱>.png（進版控）。後面接 easel 素材名時只抽那幾張
           （原圖只在生它的那個 checkout，新加一款時不必湊齊舊的原圖）。
  build    產出：
             大廳（web-lobby/img/，WebP，由 web-lobby/render.sh 內嵌進頁面）：每款兩張主視覺（寬的給電腦、手機橫拿與小卡，
             直的給手機直拿），統一曝光到同一個亮度帶、去掉雨絲這類細雜訊再壓縮；道具小圖直接取各款遊戲自己的去背素材縮小。
             後台（platform/web/ui-kit/assets/，WebP）：頁首橫幅、空狀態插圖。
  check    §2、§9 可以機器檢查的項目：尺寸、主視覺的亮度帶與亮點面積、去背的四角透明、檔案大小與大廳的總量，
           以及 web-lobby/img/ 沒有清單以外的檔（換掉的圖要刪，頁面也就不會再內嵌它）。

用法（repo 根目錄）：uv run --project art/tools python art/tools/platformart.py {extract [素材…]|build|check}
"""

from __future__ import annotations

import sys
from dataclasses import dataclass
from pathlib import Path

import numpy as np
from PIL import Image, ImageFilter

REPO = Path(__file__).resolve().parents[2]
EASEL = REPO / "art"
SOURCE = REPO / "art" / "platform" / "source"
LOBBY = REPO / "web-lobby" / "img"
KIT = REPO / "platform" / "web" / "ui-kit" / "assets"

# ───────────── 共用 ─────────────


def to_linear(rgb: np.ndarray) -> np.ndarray:
    """sRGB（0–1）轉線性光。"""
    return np.where(rgb <= 0.04045, rgb / 12.92, ((rgb + 0.055) / 1.055) ** 2.4)


def to_srgb(lin: np.ndarray) -> np.ndarray:
    """線性光轉 sRGB（0–1）。"""
    lin = np.clip(lin, 0.0, 1.0)
    return np.where(lin <= 0.0031308, lin * 12.92, 1.055 * lin ** (1 / 2.4) - 0.055)


def luminance(im: Image.Image) -> np.ndarray:
    """每個像素的相對亮度（§2：sRGB 轉線性後 0.2126R＋0.7152G＋0.0722B）。"""
    rgb = np.asarray(im.convert("RGB"), dtype=np.float64) / 255
    return to_linear(rgb) @ np.array([0.2126, 0.7152, 0.0722])


def fit(im: Image.Image, size: tuple[int, int]) -> Image.Image:
    """置中裁成 size 的比例，再縮到 size。"""
    w, h = im.size
    tw, th = size
    if w * th > h * tw:  # 太寬：裁左右
        nw = round(h * tw / th)
        im = im.crop(((w - nw) // 2, 0, (w - nw) // 2 + nw, h))
    elif w * th < h * tw:  # 太高：裁上下
        nh = round(w * th / tw)
        im = im.crop((0, (h - nh) // 2, w, (h - nh) // 2 + nh))
    return im.resize(size, Image.Resampling.LANCZOS)


# ───────────── extract ─────────────


@dataclass(frozen=True)
class Src:
    """一張 easel 原圖對應的 source。"""

    asset: str
    version: int
    name: str
    size: tuple[int, int]
    #: 透明底的素材：alpha 低於這個值視為生成殘影、清成 0（easel 去背後四周留有 1–23 的淡殘影）
    floor: int = 0


#: 大廳每一筆的 id（順序同 web-lobby/catalog.json）；老虎機的第二到五款各一筆（擁有者 2026-12-16 要五款都在大廳上）
GAMES = ("memory-rush", "baccarat", "slots", "neon-quarry", "neon-geode", "neon-glacier", "neon-hive")
#: 主視覺的 source 尺寸：產出（§10）的 1.25 倍，留給之後調整產出尺寸，不必回頭找 easel 原圖
KEY_SRC = {"wide": (1080, 720), "tall": (600, 900)}

#: 採用的 easel 版本（審查紀錄在 art/platform/README.md）
KEY_VERSION = {
    "memory-rush-wide": 2,
    "memory-rush-tall": 2,
    "neon-quarry-tall": 2,
    "neon-geode-wide": 2,
    "neon-geode-tall": 2,
    "neon-glacier-wide": 2,
    "neon-glacier-tall": 2,
}

SOURCES: tuple[Src, ...] = (
    *(
        Src(f"plat-key-{g}-{shape}", KEY_VERSION.get(f"{g}-{shape}", 1), f"key-{g}-{shape}", size)
        for g in GAMES
        for shape, size in KEY_SRC.items()
    ),
    Src("plat-office-header", 1, "office-header", (1920, 640)),
    Src("plat-office-empty", 1, "office-empty", (800, 600), floor=16),
)


def extract(only: list[str]) -> None:
    unknown = sorted(set(only) - {s.asset for s in SOURCES})
    if unknown:
        sys.exit(f"不在清單裡的素材：{'、'.join(unknown)}")
    SOURCE.mkdir(parents=True, exist_ok=True)
    for s in SOURCES:
        if only and s.asset not in only:
            continue
        path = EASEL / s.asset / f"v{s.version}.png"
        if not path.exists():
            sys.exit(
                f"找不到 easel 原圖 {path.relative_to(REPO)}（只在擁有者本機；沒有就只能跑 build 與 check）"
            )
        im = Image.open(path)
        im = im.convert("RGBA" if "A" in im.getbands() else "RGB")
        if s.floor:
            px = np.asarray(im).copy()
            px[px[:, :, 3] < s.floor] = 0
            im = Image.fromarray(px, "RGBA")
        out = fit(im, s.size)
        out.save(SOURCE / f"{s.name}.png", optimize=True)
        print(
            f"extract  {s.asset} v{s.version} {im.size[0]}×{im.size[1]} → source/{s.name}.png {out.size[0]}×{out.size[1]}"
        )


# ───────────── build ─────────────

#: 主視覺統一曝光到的平均相對亮度（§2 的亮度帶 0.04–0.08 取中間：夜場，主視覺仍是頁面上最亮的區塊）
KEY_TARGET = 0.06
#: 曝光增益的上限：霧多的圖（搶記憶體 v2 原圖平均 0.025）整張乘 2 倍以上會把霧拉成一片灰白，寧可停在帶的下緣
MAX_GAIN = 1.6
#: 曝光後高光從這裡開始柔和壓縮，不硬切成一片白（線性光）
KNEE = 0.6


@dataclass(frozen=True)
class Out:
    """build 的一個輸出。"""

    #: 來源：art/platform/source/ 底下的名稱，或 repo 裡的路徑（道具小圖取各款遊戲自己的素材）
    src: str
    path: Path
    #: 寬高；高是 0 時照來源的比例算（道具小圖）
    size: tuple[int, int]
    quality: int
    #: 位元組上限（§9）；大廳的圖內嵌進頁面，每一份都算進頁面大小
    budget: int
    #: key：主視覺，統一曝光並去細雜訊；prop：去背的道具小圖；其餘照原樣縮
    kind: str = ""
    #: 下緣壓暗（主視覺）：(從圖高的哪裡開始, 到底邊時亮度乘多少)。疊字與「開始」的那一帶太亮時用，見 §2「疊字區」
    shade: tuple[float, float] | None = None


#: 道具小圖：主視覺上會飄、會出框的去背素材，直接取各款遊戲自己的圖（和遊戲裡長得一樣）。寬是電腦版顯示寬的 1.3 倍左右
PROPS: tuple[tuple[str, str, int], ...] = (
    ("prop-module", "art/memory-rush/source/module.png", 200),
    ("prop-memcard", "art/memory-rush/source/card.png", 96),
    ("prop-chip", "games/baccarat/web/src/assets/chip-1000.webp", 112),
    ("prop-chip-red", "games/baccarat/web/src/assets/chip-100.webp", 96),
    ("prop-cherry", "games/slots/web/src/assets/neon-orchard/cherry.webp", 150),
    ("prop-star", "games/slots/web/src/assets/neon-orchard/wild.webp", 128),
    ("prop-ruby", "games/slots/web/src/assets/neon-quarry/ruby.webp", 150),
    ("prop-cart", "games/slots/web/src/assets/neon-quarry/cart.webp", 128),
    ("prop-cluster", "games/slots/web/src/assets/neon-geode/cluster.webp", 150),
    ("prop-bat", "games/slots/web/src/assets/neon-geode/bat.webp", 128),
    ("prop-penguin", "games/slots/web/src/assets/neon-glacier/penguin.webp", 150),
    ("prop-flake", "games/slots/web/src/assets/neon-glacier/flake.webp", 128),
    ("prop-butterfly", "games/slots/web/src/assets/neon-hive/butterfly.webp", 150),
    ("prop-nectar", "games/slots/web/src/assets/neon-hive/nectar.webp", 128),
)
KEY_OUT = {"wide": (864, 576), "tall": (480, 720)}
#: 霓虹果園兩張的地面是積水倒影，下緣比另外兩款亮得多（asset-reviewer 2026-12-10：寬圖下兩成 p95 0.134、另外兩款 0.02 上下）
KEY_SHADE = {"slots-wide": (0.55, 0.15), "slots-tall": (0.5, 0.2)}
#: 個別放寬曝光增益的上限（MAX_GAIN 防的是霧被拉成灰白，沒有霧的暗圖可以多拉）。霓虹礦坑直圖 v2 把機台縮小、置中後
#: 暗的岩壁變多，原圖平均 0.025，1.6 倍只到 0.0399，掉出亮度帶；畫面是乾的岩洞、沒有霧
KEY_GAIN = {"neon-quarry-tall": 1.8}
OUTS: tuple[Out, ...] = (
    *(
        Out(
            f"key-{g}-{shape}",
            LOBBY / f"key-{g}-{shape}.webp",
            size,
            55,
            40_000,
            kind="key",
            shade=KEY_SHADE.get(f"{g}-{shape}"),
        )
        for g in GAMES
        for shape, size in KEY_OUT.items()
    ),
    *(Out(src, LOBBY / f"{name}.webp", (w, 0), 80, 12_000, kind="prop") for name, src, w in PROPS),
    Out("office-header", KIT / "office-header.webp", (1920, 640), 70, 90_000),
    Out("office-empty", KIT / "office-empty.webp", (480, 360), 82, 40_000),
)
#: 疊字區（§2）：(名稱, (左, 上, 右, 下) 占圖寬高的比例, p95 相對亮度上限)。上限是提案：
#: 2026-12-10 asset-reviewer 量過，過關的幾張落在 0.01–0.07，霓虹果園積水倒影的下緣 0.134 擋下
ZONES: dict[str, tuple[tuple[str, tuple[float, float, float, float], float], ...]] = {
    "wide": (("左四成", (0.0, 0.0, 0.4, 1.0), 0.08), ("下兩成", (0.0, 0.8, 1.0, 1.0), 0.05)),
    "tall": (("下三分之一", (0.0, 0.67, 1.0, 1.0), 0.07),),
}
#: 大廳內嵌的圖合計上限（§9）：頁面不快取，每次進大廳都整頁下載。2026-12-16 擁有者要老虎機五款都在大廳上，
#: 七筆實際 399,482 B，上限從 200,000 B 提到 420,000 B（留約 20 KB 給換圖），改這裡要連 web-lobby/render.sh 一起改
LOBBY_BUDGET = 420_000


def expose(im: Image.Image, target: float, max_gain: float = 8.0) -> tuple[Image.Image, float]:
    """在線性光裡乘一個增益，讓平均相對亮度落在 target（增益最多 max_gain）；高光過 KNEE 後柔和壓縮。回傳新圖與增益。"""
    rgb = np.asarray(im.convert("RGB"), dtype=np.float64) / 255
    lin = to_linear(rgb)
    weights = np.array([0.2126, 0.7152, 0.0722])

    def apply(gain: float) -> np.ndarray:
        x = lin * gain
        over = x > KNEE
        x[over] = KNEE + (1 - KNEE) * np.tanh((x[over] - KNEE) / (1 - KNEE))
        return x

    lo, hi = 0.25, 8.0  # 壓縮讓平均亮度對增益單調但非線性，用二分法找
    for _ in range(40):
        mid = (lo + hi) / 2
        if (apply(mid) @ weights).mean() < target:
            lo = mid
        else:
            hi = mid
    gain = min((lo + hi) / 2, max_gain)
    out = np.round(to_srgb(apply(gain)) * 255).astype(np.uint8)
    return Image.fromarray(out, "RGB"), gain


def shade_bottom(im: Image.Image, start: float, low: float) -> Image.Image:
    """從圖高 start 處往下、在線性光裡平滑壓暗，到底邊時亮度乘 low。"""
    lin = to_linear(np.asarray(im.convert("RGB"), dtype=np.float64) / 255)
    y = np.linspace(0.0, 1.0, lin.shape[0])
    t = np.clip((y - start) / (1 - start), 0.0, 1.0)
    lin *= (1 - (1 - low) * t * t * (3 - 2 * t))[:, None, None]
    return Image.fromarray(np.round(to_srgb(lin) * 255).astype(np.uint8), "RGB")


def source_of(o: Out) -> Path:
    return REPO / o.src if "/" in o.src else SOURCE / f"{o.src}.png"


def target_size(o: Out, im: Image.Image) -> tuple[int, int]:
    w, h = o.size
    return (w, h) if h else (w, round(im.size[1] * w / im.size[0]))


def build() -> None:
    for o in OUTS:
        im = Image.open(source_of(o))
        note = ""
        if o.kind == "key":
            im, gain = expose(im, KEY_TARGET, KEY_GAIN.get(o.src.removeprefix("key-"), MAX_GAIN))
            note = f"，曝光增益 {gain:.2f}"
            if o.shade:
                im = shade_bottom(im, *o.shade)
                note += f"，下緣從 {o.shade[0]:.0%} 起壓暗到 {o.shade[1]:.0%}"
        if o.kind == "prop":
            im = im.convert("RGBA")
        im = fit(im, target_size(o, im))
        if o.kind == "key":
            # 3×3 中值：雨絲、光塵這類一兩個像素的細雜訊佔掉大半檔案，抹掉後大小約少三成，縮在頁面上看不出差別
            im = im.filter(ImageFilter.MedianFilter(3))
        o.path.parent.mkdir(parents=True, exist_ok=True)
        alpha = im.mode == "RGBA"
        im.save(o.path, "WEBP", quality=o.quality, method=6, alpha_quality=100 if alpha else 0, exact=alpha)
        print(
            f"build    {source_of(o).relative_to(REPO)} → {o.path.relative_to(REPO)} {im.size[0]}×{im.size[1]}，{o.path.stat().st_size:,} B{note}"
        )


# ───────────── check ─────────────


def check() -> int:
    fails: list[str] = []

    def need(ok: bool, msg: str) -> None:
        print(("通過    " if ok else "未通過  ") + msg)
        if not ok:
            fails.append(msg)

    means: dict[str, dict[str, float]] = {shape: {} for shape in KEY_OUT}
    for o in OUTS:
        rel = o.path.relative_to(REPO)
        if not o.path.exists():
            need(False, f"{rel} 不存在（先跑 build）")
            continue
        im = Image.open(o.path)
        need(im.format == "WEBP", f"{rel} 是 WebP")
        if o.size[1]:
            need(im.size == o.size, f"{rel} 尺寸 {im.size[0]}×{im.size[1]}（要 {o.size[0]}×{o.size[1]}）")
        else:
            need(im.size[0] == o.size[0], f"{rel} 寬 {im.size[0]}（要 {o.size[0]}）")
        n = o.path.stat().st_size
        need(n <= o.budget, f"{rel} {n:,} B ≤ {o.budget:,} B")
        if o.kind == "key":
            lum = luminance(im)
            shape = o.src.rsplit("-", 1)[1]
            means[shape][o.src] = m = float(lum.mean())
            need(0.04 <= m <= 0.08, f"{rel} 平均相對亮度 {m:.3f} 在 0.04–0.08（§2）")
            bright = float((lum > 0.5).mean())
            need(bright <= 0.05, f"{rel} 亮點（相對亮度 > 0.5）{bright:.1%} ≤ 5%（§2：不搶按鈕）")
            # 疊字區（§2）：網頁的標題、說明與「開始」疊在這裡，再蓋一層暗漸層；底圖先要暗而平
            h, w = lum.shape
            for zone, px, limit in ZONES[shape]:
                part = lum[int(h * px[1]) : int(h * px[3]), int(w * px[0]) : int(w * px[2])]
                p95 = float(np.percentile(part, 95))
                need(p95 <= limit, f"{rel} 疊字區（{zone}）亮度 p95 {p95:.3f} ≤ {limit}（§2）")
        if o.kind == "prop":
            # 道具小圖貼齊外框裁切（主機板、牌貼到邊），量的是「真的去了背」：四個角全透明，最外圈沒有一個像素是實心的
            a = np.asarray(im.convert("RGBA"))[:, :, 3]
            rim = np.concatenate([a[0], a[-1], a[:, 0], a[:, -1]])
            ok = max(a[0, 0], a[0, -1], a[-1, 0], a[-1, -1]) == 0 and int(rim.max()) < 255
            need(ok, f"{rel} 去背：四角全透明、最外圈沒有實心像素（最外圈最大 alpha {int(rim.max())}）")
        if o.src == "office-empty":
            a = np.asarray(im.convert("RGBA"))[:, :, 3]
            corners = [a[:8, :8].max(), a[:8, -8:].max(), a[-8:, :8].max(), a[-8:, -8:].max()]
            need(max(corners) == 0, f"{rel} 四角全透明（放在任何底色的卡片上都沒有方框）")
    for shape, ms in means.items():
        if len(ms) == len(GAMES):
            spread = max(ms.values()) / min(ms.values())
            need(
                spread <= 1.5,
                f"{len(ms)} 張{'寬' if shape == 'wide' else '直'}的主視覺亮度差 {spread:.2f} 倍 ≤ 1.5（§2）",
            )
    lobby = [o.path for o in OUTS if o.path.parent == LOBBY]
    total = sum(p.stat().st_size for p in lobby if p.exists())
    need(total <= LOBBY_BUDGET, f"大廳內嵌的圖合計 {total:,} B ≤ {LOBBY_BUDGET:,} B（§9）")
    stray = sorted(p.name for p in LOBBY.iterdir() if p not in lobby) if LOBBY.exists() else []
    need(not stray, f"web-lobby/img/ 只有清單裡的圖（多出：{'、'.join(stray) or '無'}）")
    print("platformart check：全部通過" if not fails else f"platformart check：{len(fails)} 項未通過")
    return 1 if fails else 0


def main() -> int:
    cmd = sys.argv[1] if len(sys.argv) > 1 else ""
    if cmd == "extract":
        extract(sys.argv[2:])
        return 0
    if cmd == "build":
        build()
        return 0
    if cmd == "check":
        return check()
    print("用法：platformart.py {extract|build|check}", file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main())
