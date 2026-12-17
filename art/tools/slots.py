"""老虎機素材後製（games/slots/docs/art-direction.md §8–§10）。

三段：
  extract  從 easel 的原圖（art/<素材>/v<N>.png，只在擁有者本機）裁出符號、背景與主題角色的切入圖。符號圖的外圈光暈去背後會留下
           雜色斑點、還彼此相連，所以只留「本體」加 3 px 過渡，光暈改由 CSS 依色票畫；存成
           art/slots/source/<款式>/<名稱>.png（進版控；最多 4 倍於 @1x）。
  build    從 source 縮到 §8 的尺寸，輸出 WebP 到 games/slots/web/src/assets/<款式>/。
  check    §10 可以機器檢查的項目：尺寸、透明與四角、白邊、符號的外形彼此不同、背景中央（轉輪區）夠暗夠平、
           切入圖的主體佔比、檔案大小。

用法（repo 根目錄）：uv run --project art/tools python art/tools/slots.py {extract|build|check}
extract 後面可以接款式 id，只裁那一款（easel 原圖只在生成它的那台機器、那個工作樹，其他款的原圖不一定在）。
"""

from __future__ import annotations

import sys
from dataclasses import dataclass
from pathlib import Path

import numpy as np
from PIL import Image, ImageFilter

REPO = Path(__file__).resolve().parents[2]
EASEL = REPO / "art"
SOURCE = REPO / "art" / "slots" / "source"
OUT = REPO / "games" / "slots" / "web" / "src" / "assets"

# ───────────── extract ─────────────


@dataclass(frozen=True)
class Sheet:
    """一張 easel 原圖切成幾個符號；names 依閱讀順序（由上而下、由左而右）。"""

    title: str
    asset: str
    version: int
    names: tuple[str, ...]


SHEETS = (
    Sheet(
        "neon-orchard",
        "slots-orchard-symbols",
        1,
        ("wild", "seven", "bell", "melon", "grape", "plum", "lemon", "cherry"),
    ),
    Sheet(
        "neon-quarry",
        "slots-quarry-symbols",
        1,
        ("diamond", "ruby", "emerald", "sapphire", "wild", "ace", "king", "queen", "jack", "cart"),
    ),
    Sheet(
        "neon-geode",
        "slots-geode-symbols",
        1,
        ("wild", "cluster", "fossil", "bat", "mushroom", "stalactite", "ace", "king", "queen", "jack"),
    ),
    Sheet(
        "neon-glacier",
        "slots-glacier-symbols",
        1,
        ("wild", "star", "penguin", "axe", "flake", "ace", "king", "queen", "jack", "ice"),
    ),
    Sheet(
        "neon-hive",
        "slots-hive-symbols",
        2,
        ("wild", "nectar", "dragonfly", "butterfly", "firefly", "flower", "ace", "king", "queen", "jack"),
    ),
)


@dataclass(frozen=True)
class Backdrop:
    title: str
    name: str
    asset: str
    version: int
    #: WebP 有損品質。78 夠大部分背景；幾乎全黑、只有極淡浮紋的背景在 78 會把浮紋與漸層壓成方塊
    #: （第五款的蜂巢紋：78 是 8 KB、浮紋全失，95 是 30 KB、浮紋與漸層都在），這種背景提高到 95。
    quality: int = 78


BACKDROPS = (
    Backdrop("neon-orchard", "bg", "slots-orchard-bg", 1),
    Backdrop("neon-quarry", "bg", "slots-quarry-bg", 1),
    Backdrop("neon-quarry", "bg-free", "slots-quarry-bg", 2),
    Backdrop("neon-geode", "bg", "slots-geode-bg", 1),
    Backdrop("neon-glacier", "bg", "slots-glacier-bg", 1),
    Backdrop("neon-hive", "bg", "slots-hive-bg", 1, quality=95),
)

@dataclass(frozen=True)
class Cutin:
    """主題角色的切入圖（game-rules §12.3、art-direction §8 S11）：一張直式透明圖，光暈是畫的一部分、保留。"""

    title: str
    asset: str
    version: int


CUTINS = (Cutin("neon-geode", "geode-guardian-cutin", 1),)
#: 切入圖輸出的檔名（ui/celebrate.ts 依這個名字找）。
CUTIN_NAME = "fx-cutin"
#: 不透明度低於這個值的像素清成全透明：原圖四周有一層幾乎看不見的霧，留著會讓 WebP 變大、四角不是 0。
HAZE = 6

#: 不透明度到這個值以上才算符號本體；光暈與雜斑都在它下面。
CORE = 170
#: 開運算的核（去掉本體外的小斑點），與本體外保留的過渡寬度（核 7 = 3 px）。
OPEN, KEEP = 5, 7
#: 投影切割時，兩個符號之間至少要有的空白。
GAP = 24


def load_rgba(path: Path) -> np.ndarray:
    return np.array(Image.open(path).convert("RGBA"))


def strip_glow(im: np.ndarray) -> np.ndarray:
    """只留本體與 3 px 過渡；不透明處補滿到 255，透明處的顏色清成 0。"""
    a = im[:, :, 3]
    core = Image.fromarray(((a >= CORE) * 255).astype(np.uint8))
    core = core.filter(ImageFilter.MinFilter(OPEN)).filter(ImageFilter.MaxFilter(OPEN))
    keep = np.array(core.filter(ImageFilter.MaxFilter(KEEP))) > 0
    out = im.copy()
    a2 = np.where(keep, a, 0).astype(np.int32)
    a2[a2 >= 232] = 255
    out[:, :, 3] = a2.astype(np.uint8)
    out[a2 == 0, :3] = 0
    return out


def runs(mask_1d: np.ndarray, gap: int) -> list[tuple[int, int]]:
    """一維投影上的實心區段；中間的空白短於 gap 時併成同一段。"""
    idx = np.flatnonzero(mask_1d)
    if idx.size == 0:
        return []
    out: list[tuple[int, int]] = []
    start = prev = int(idx[0])
    for i in idx[1:]:
        i = int(i)
        if i - prev > gap:
            out.append((start, prev + 1))
            start = i
        prev = i
    out.append((start, prev + 1))
    return out


def split(mask: np.ndarray, gap: int) -> list[tuple[int, int, int, int]]:
    """依投影切成列、再切成欄；回傳 (x0, y0, x1, y1)，閱讀順序。"""
    boxes: list[tuple[int, int, int, int]] = []
    for y0, y1 in runs(mask.any(axis=1), gap):
        band = mask[y0:y1]
        for x0, x1 in runs(band.any(axis=0), gap):
            sub = band[:, x0:x1]
            ys = np.flatnonzero(sub.any(axis=1))
            boxes.append((x0, y0 + int(ys[0]), x1, y0 + int(ys[-1]) + 1))
    return boxes


def resize(im: Image.Image, size: tuple[int, int]) -> Image.Image:
    """以預乘 alpha 縮放，邊緣不會帶出透明處的底色。"""
    return im.convert("RGBa").resize(size, Image.Resampling.LANCZOS).convert("RGBA")


def extract(only: str | None = None) -> None:
    for sheet in SHEETS:
        if only is not None and sheet.title != only:
            continue
        im = strip_glow(load_rgba(EASEL / sheet.asset / f"v{sheet.version}.png"))
        boxes = split(im[:, :, 3] > 0, GAP)
        if len(boxes) != len(sheet.names):
            sys.exit(f"{sheet.asset} v{sheet.version}：切出 {len(boxes)} 個物件，預期 {len(sheet.names)} 個")
        folder = SOURCE / sheet.title
        folder.mkdir(parents=True, exist_ok=True)
        cap = SYMBOL[0] * 4
        for name, (x0, y0, x1, y1) in zip(sheet.names, boxes, strict=True):
            crop = Image.fromarray(im).crop((x0 - 2, y0 - 2, x1 + 2, y1 + 2))
            s = min(1.0, cap / crop.width, cap / crop.height)
            if s < 1.0:
                crop = resize(crop, (round(crop.width * s), round(crop.height * s)))
            crop.save(folder / f"{name}.png", optimize=True)
            print(
                f"source/{sheet.title}/{name}.png {crop.width}×{crop.height}（{sheet.asset} v{sheet.version}）"
            )
    for bd in BACKDROPS:
        if only is not None and bd.title != only:
            continue
        im = Image.open(EASEL / bd.asset / f"v{bd.version}.png").convert("RGB")
        im = cover(im, (BACKDROP[0] * 2, BACKDROP[1] * 2)) if im.width > BACKDROP[0] * 2 else im
        folder = SOURCE / bd.title
        folder.mkdir(parents=True, exist_ok=True)
        im.save(folder / f"{bd.name}.png", optimize=True)
        print(f"source/{bd.title}/{bd.name}.png {im.width}×{im.height}（{bd.asset} v{bd.version}）")
    extract_cutins(only)


def extract_cutins(only: str | None = None) -> None:
    for cut in CUTINS:
        if only is not None and cut.title != only:
            continue
        a = load_rgba(EASEL / cut.asset / f"v{cut.version}.png")
        a[a[:, :, 3] < HAZE] = 0
        ys, xs = np.nonzero(a[:, :, 3])
        crop = Image.fromarray(a).crop((int(xs.min()), int(ys.min()), int(xs.max()) + 1, int(ys.max()) + 1))
        folder = SOURCE / cut.title
        folder.mkdir(parents=True, exist_ok=True)
        crop.save(folder / f"{CUTIN_NAME}.png", optimize=True)
        print(f"source/{cut.title}/{CUTIN_NAME}.png {crop.width}×{crop.height}（{cut.asset} v{cut.version}）")


# ───────────── build ─────────────

#: 符號：轉輪格在桌機最大約 120 px，2 倍是 240；四周留 8 px 給 CSS 的光暈不被裁掉。
SYMBOL = (256, 256)
#: 背景：cover 鋪滿整個畫面；桌機 1280×720 的 1.5 倍，手機橫向 2 倍也夠（844×390 → 1688×780）。
BACKDROP = (1920, 1080)
#: 切入圖：主體（去掉外圍淡霧後約 0.94:1）等比縮進、置中靠下。畫面上約是轉輪區高度的 92%（桌機 1280×720 約 430 px），
#: 這個尺寸約 1.6 倍；只演 2 秒、一直在動，不用到 2 倍，檔案才小。
CUTIN = (640, 680)


def cover(im: Image.Image, size: tuple[int, int]) -> Image.Image:
    """等比縮放到蓋滿 size，置中裁掉多的部分。"""
    s = max(size[0] / im.width, size[1] / im.height)
    w, h = round(im.width * s), round(im.height * s)
    im = im.resize((w, h), Image.Resampling.LANCZOS)
    x, y = (w - size[0]) // 2, (h - size[1]) // 2
    return im.crop((x, y, x + size[0], y + size[1]))


def fit_alpha(im: Image.Image, size: tuple[int, int], margin: int) -> Image.Image:
    """等比縮進 size（四周留 margin 透明邊），置中。"""
    inner = (size[0] - 2 * margin, size[1] - 2 * margin)
    s = min(inner[0] / im.width, inner[1] / im.height)
    body = resize(im, (round(im.width * s), round(im.height * s)))
    canvas = Image.new("RGBA", size, (0, 0, 0, 0))
    canvas.alpha_composite(body, ((size[0] - body.width) // 2, (size[1] - body.height) // 2))
    return canvas


def save_webp(im: Image.Image, path: Path, quality: int = 78) -> None:
    if im.mode == "RGBA":
        # 透明度無損，邊緣一定是 0（WebP 的有損 alpha 會在角落留下 1–3 的殘值）
        a = np.array(im)
        a[a[:, :, 3] == 0, :3] = 0
        Image.fromarray(a).save(path, "WEBP", quality=88, alpha_quality=100, method=6)
    else:
        im.save(path, "WEBP", quality=quality, method=6)


def outputs() -> list[tuple[str, str, bool, int]]:
    """(款式, 名稱, 是不是符號, 背景的 WebP 品質；符號不用)。"""
    out = [(s.title, n, True, 0) for s in SHEETS for n in s.names]
    return out + [(b.title, b.name, False, b.quality) for b in BACKDROPS]


def build() -> None:
    for title, name, symbol, quality in outputs():
        src = Image.open(SOURCE / title / f"{name}.png")
        im = fit_alpha(src.convert("RGBA"), SYMBOL, 8) if symbol else cover(src.convert("RGB"), BACKDROP)
        folder = OUT / title
        folder.mkdir(parents=True, exist_ok=True)
        path = folder / f"{name}.webp"
        save_webp(im, path, quality)
        print(f"{path.relative_to(REPO)} {im.width}×{im.height} {path.stat().st_size / 1024:.1f} KB")
    build_cutins()


def build_cutins() -> None:
    for cut in CUTINS:
        src = Image.open(SOURCE / cut.title / f"{CUTIN_NAME}.png").convert("RGBA")
        s = min(CUTIN[0] / src.width, CUTIN[1] / src.height)
        body = resize(src, (round(src.width * s), round(src.height * s)))
        im = Image.new("RGBA", CUTIN, (0, 0, 0, 0))
        im.alpha_composite(body, ((CUTIN[0] - body.width) // 2, CUTIN[1] - body.height))
        path = OUT / cut.title / f"{CUTIN_NAME}.webp"
        save_webp(im, path)
        print(f"{path.relative_to(REPO)} {im.width}×{im.height} {path.stat().st_size / 1024:.1f} KB")


# ───────────── check ─────────────

LIMITS = {
    "symbol_kb": 40,
    "backdrop_kb": 220,
    # 背景中央 70%（轉輪區）的平均相對亮度上限與第 99 百分位上限：轉輪格是深色底，背景要更暗才不搶。
    "center_mean": 0.02,
    "center_p99": 0.06,
    # 兩個符號的剪影重疊率（IoU）上限：同款內任兩個外形要分得開，不只靠顏色。
    # 校準（2026-12-10）：同一外形只換顏色是 1.00；第一批素材最像的一對是紅寶石與礦車 0.86、李子與檸檬 0.82，
    # 肉眼都分得開。灰階差試過不能用：同一顆寶石換色就差 0.12，和不同寶石（0.14）分不開。
    "silhouette_iou": 0.95,
    "halo": 60.0,
    # 切入圖：檔案大小，以及主體（不透明度 ≥ 170）佔畫面的比例下限，太小代表縮放或裁切出錯。
    "cutin_kb": 160,
    "cutin_body": 0.2,
}


def rel_lum(rgb: np.ndarray) -> np.ndarray:
    c = rgb.astype(np.float64) / 255.0
    c = np.where(c <= 0.04045, c / 12.92, ((c + 0.055) / 1.055) ** 2.4)
    return 0.2126 * c[..., 0] + 0.7152 * c[..., 1] + 0.0722 * c[..., 2]


def white_halo(a: np.ndarray) -> float:
    """半透明邊緣像素的平均亮度減去內部實心像素的平均亮度；大代表去背留下白邊。"""
    rgb, alpha = a[:, :, :3].astype(np.float64), a[:, :, 3]
    edge = (alpha > 0) & (alpha < 200)
    solid = alpha == 255
    if not edge.any() or not solid.any():
        return 0.0
    return float(rgb[edge].mean() - rgb[solid].mean())


def silhouette(a: np.ndarray) -> np.ndarray:
    return np.array(Image.fromarray(((a[:, :, 3] > 127) * 255).astype(np.uint8)).resize((64, 64))) > 127


def check() -> None:
    bad: list[str] = []
    shapes: dict[str, list[tuple[str, np.ndarray]]] = {}
    for title, name, symbol, _ in outputs():
        path = OUT / title / f"{name}.webp"
        if not path.exists():
            bad.append(f"{path.relative_to(REPO)} 不存在（先跑 build）")
            continue
        im = Image.open(path)
        kb = path.stat().st_size / 1024
        tag = f"{title}/{name}"
        if symbol:
            a = np.array(im.convert("RGBA"))
            if im.size != SYMBOL:
                bad.append(f"{tag} 尺寸 {im.size}，應為 {SYMBOL}")
            if im.mode != "RGBA":
                bad.append(f"{tag} 不是透明圖")
            corners = [a[0, 0, 3], a[0, -1, 3], a[-1, 0, 3], a[-1, -1, 3]]
            if max(corners) != 0:
                bad.append(f"{tag} 四角不透明 {corners}")
            if (h := white_halo(a)) > LIMITS["halo"]:
                bad.append(f"{tag} 邊緣比內部亮 {h:.0f}（白邊）")
            if kb > LIMITS["symbol_kb"]:
                bad.append(f"{tag} {kb:.1f} KB，上限 {LIMITS['symbol_kb']}")
            shapes.setdefault(title, []).append((name, silhouette(a)))
        else:
            rgb = np.array(im.convert("RGB"))
            if im.size != BACKDROP:
                bad.append(f"{tag} 尺寸 {im.size}，應為 {BACKDROP}")
            h, w = rgb.shape[:2]
            center = rel_lum(rgb[int(h * 0.15) : int(h * 0.85), int(w * 0.15) : int(w * 0.85)])
            mean, p99 = float(center.mean()), float(np.percentile(center, 99))
            if mean > LIMITS["center_mean"] or p99 > LIMITS["center_p99"]:
                bad.append(
                    f"{tag} 轉輪區太亮：平均 {mean:.4f}（上限 {LIMITS['center_mean']}）、"
                    f"p99 {p99:.4f}（上限 {LIMITS['center_p99']}）"
                )
            if kb > LIMITS["backdrop_kb"]:
                bad.append(f"{tag} {kb:.1f} KB，上限 {LIMITS['backdrop_kb']}")
            print(f"{tag} 轉輪區平均亮度 {mean:.4f}、p99 {p99:.4f}，{kb:.1f} KB")
    for cut in CUTINS:
        check_cutin(cut, bad)
    for title, items in shapes.items():
        worst = (0.0, "", "")
        for i, (na, sa) in enumerate(items):
            for nb, sb in items[i + 1 :]:
                iou = float((sa & sb).sum() / max(1, (sa | sb).sum()))
                worst = max(worst, (iou, na, nb))
                if iou > LIMITS["silhouette_iou"]:
                    bad.append(f"{title} {na} 與 {nb} 的剪影重疊 {iou:.2f}，上限 {LIMITS['silhouette_iou']}")
        print(f"{title} 剪影最像的一對：{worst[1]} 與 {worst[2]}，重疊 {worst[0]:.2f}")
    if bad:
        print("\n".join(f"不合格：{b}" for b in bad))
        sys.exit(1)
    print("§10 自動檢查全部通過")


def check_cutin(cut: Cutin, bad: list[str]) -> None:
    path = OUT / cut.title / f"{CUTIN_NAME}.webp"
    tag = f"{cut.title}/{CUTIN_NAME}"
    if not path.exists():
        bad.append(f"{path.relative_to(REPO)} 不存在（先跑 build）")
        return
    im = Image.open(path)
    a = np.array(im.convert("RGBA"))
    kb = path.stat().st_size / 1024
    if im.size != CUTIN:
        bad.append(f"{tag} 尺寸 {im.size}，應為 {CUTIN}")
    if im.mode != "RGBA":
        bad.append(f"{tag} 不是透明圖")
    corners = [a[0, 0, 3], a[0, -1, 3], a[-1, 0, 3], a[-1, -1, 3]]
    if max(corners) != 0:
        bad.append(f"{tag} 四角不透明 {corners}")
    body = float((a[:, :, 3] >= 170).mean())
    if body < LIMITS["cutin_body"]:
        bad.append(f"{tag} 主體只佔 {body:.2f}，下限 {LIMITS['cutin_body']}")
    if kb > LIMITS["cutin_kb"]:
        bad.append(f"{tag} {kb:.1f} KB，上限 {LIMITS['cutin_kb']}")
    print(f"{tag} 主體佔 {body:.2f}，{kb:.1f} KB")


if __name__ == "__main__":
    cmds = {"extract": extract, "build": build, "check": check}
    if len(sys.argv) not in (2, 3) or sys.argv[1] not in cmds or (len(sys.argv) == 3 and sys.argv[1] != "extract"):
        sys.exit(f"用法：{sys.argv[0]} {{{'|'.join(cmds)}}}（extract 可以再接款式 id）")
    if len(sys.argv) == 3:
        titles = {s.title for s in SHEETS} | {b.title for b in BACKDROPS} | {c.title for c in CUTINS}
        if sys.argv[2] not in titles:
            sys.exit(f"不認得的款式 {sys.argv[2]}；有 {', '.join(sorted(titles))}")
        extract(sys.argv[2])
    else:
        cmds[sys.argv[1]]()
