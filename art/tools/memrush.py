"""搶記憶體素材後製（games/memory-rush/docs/art-direction.md §9、§11；docs/frontend.md §7）。

三段：
  extract  從 easel 的原始圖（art/<素材>/v<N>.png，只在擁有者本機）裁出每個精靈，清掉生成時留下的淡殘影、
           把不透明處補滿到 255，存成 art/memory-rush/source/<名稱>.png（進版控；最多 4 倍於 @1x）。
  build    從 source 縮到 §9 尺寸，衍生受擊白、殘影、光暈、虛線外框、座位換色、自己的外框，
           打包成 @1x、@0.5x 兩份圖集；背景、警告條、Logo 徽章另存。輸出到 games/memory-rush/web/src/assets/。
  check    §11 可以機器檢查的項目：透明、四角、白邊、尺寸偶數、影格等寬、圖集 ≤ 2048²，
           以及可讀性（背景不搶眼、電路板與碎屑對背景的對比、座位色占比，門檻見 READABILITY）。

用法（repo 根目錄）：uv run --project art/tools python art/tools/memrush.py {extract|build|check}
"""

from __future__ import annotations

import json
import sys
from dataclasses import dataclass
from pathlib import Path

import numpy as np
from PIL import Image, ImageFilter

REPO = Path(__file__).resolve().parents[2]
EASEL = REPO / "art"
SOURCE = REPO / "art" / "memory-rush" / "source"
OUT = REPO / "games" / "memory-rush" / "web" / "src" / "assets"

# ───────────── extract ─────────────


@dataclass(frozen=True)
class Cut:
    """從一張 easel 原圖裁出的一組精靈。"""

    asset: str
    version: int
    #: 依閱讀順序（逐列、列內由左到右）對應的名稱
    names: tuple[str, ...]
    #: 各精靈 @1x 的尺寸（決定 source 最多保留多大：4 倍）
    size: tuple[int, int]
    #: alpha 低於這個值視為生成殘影、清成 0；帶光暈的特效要設低
    floor: int = 24
    #: 同一列裡兩個物件之間至少隔多少空白像素才算分開
    gap: int = 40
    #: 用另一個素材的外框裁切（受損版和一般版要完全對齊）
    bbox_from: tuple[str, int] | None = None


CUTS: tuple[Cut, ...] = (
    Cut("mr-targets", 1, ("card", "module", "ssd", "refurb"), (128, 44)),
    Cut("mr-gpu-boss", 1, ("boss",), (300, 136)),
    Cut("mr-gpu-boss", 2, ("boss-damaged",), (300, 136), bbox_from=("mr-gpu-boss", 1)),
    Cut("mr-gpu-fan", 1, ("fan",), (88, 88)),
    Cut(
        "mr-fx-sheet",
        1,
        tuple(f"shard-{i}" for i in range(1, 7))
        + tuple(f"spark-{i}" for i in range(1, 5))
        + tuple(f"coin-{i}" for i in range(1, 7)),
        (24, 24),
        floor=10,
        gap=40,
    ),
    Cut("mr-turret-base", 1, ("turret",), (120, 64)),
    Cut("mr-barrel", 1, ("barrel", "flash-1", "flash-2"), (48, 72), floor=10, gap=120),
    Cut("mr-boss-warning", 1, ("warning",), (1600, 80)),
    Cut("mr-logo-emblem", 1, ("emblem",), (640, 200)),
)


def load_rgba(path: Path) -> np.ndarray:
    return np.array(Image.open(path).convert("RGBA"))


def clean_alpha(a: np.ndarray, floor: int) -> np.ndarray:
    """生成的去背圖：不透明處只到 250–254，背景留著 1–24 的淡殘影。補滿與清掉。"""
    a = a.astype(np.int32)
    a[a < floor] = 0
    a[a >= 232] = 255
    return a.astype(np.uint8)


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


def split(a: np.ndarray, gap: int) -> list[tuple[int, int, int, int]]:
    """依投影切成列、再切成欄；回傳 (x0, y0, x1, y1)，閱讀順序。"""
    boxes: list[tuple[int, int, int, int]] = []
    for y0, y1 in runs((a > 0).any(axis=1), gap):
        band = a[y0:y1]
        for x0, x1 in runs((band > 0).any(axis=0), gap):
            sub = band[:, x0:x1] > 0
            ys = np.flatnonzero(sub.any(axis=1))
            boxes.append((x0, y0 + int(ys[0]), x1, y0 + int(ys[-1]) + 1))
    return boxes


def extract() -> None:
    SOURCE.mkdir(parents=True, exist_ok=True)
    boxes_by_asset: dict[tuple[str, int], list[tuple[int, int, int, int]]] = {}
    for cut in CUTS:
        im = load_rgba(EASEL / cut.asset / f"v{cut.version}.png")
        im[:, :, 3] = clean_alpha(im[:, :, 3], cut.floor)
        im[im[:, :, 3] == 0, :3] = 0
        if cut.bbox_from is not None:
            boxes = boxes_by_asset[cut.bbox_from]
        else:
            boxes = split(im[:, :, 3], cut.gap)
        boxes_by_asset[(cut.asset, cut.version)] = boxes
        if len(boxes) != len(cut.names):
            sys.exit(f"{cut.asset} v{cut.version}：切出 {len(boxes)} 個物件，預期 {len(cut.names)} 個")
        cap = (cut.size[0] * 4, cut.size[1] * 4)
        for name, (x0, y0, x1, y1) in zip(cut.names, boxes, strict=True):
            m = 2
            crop = Image.fromarray(im).crop((x0 - m, y0 - m, x1 + m, y1 + m))
            scale = min(1.0, cap[0] / crop.width, cap[1] / crop.height) if name != "warning" else 1.0
            if scale < 1.0:
                crop = resize(crop, (round(crop.width * scale), round(crop.height * scale)))
            crop.save(SOURCE / f"{name}.png", optimize=True)
            print(f"source/{name}.png {crop.width}×{crop.height}（{cut.asset} v{cut.version}）")
    bg = Image.open(EASEL / "mr-board-bg" / "v1.png").convert("RGB")
    bg.save(SOURCE / "board.png", optimize=True)
    print(f"source/board.png {bg.width}×{bg.height}（mr-board-bg v1）")


# ───────────── build ─────────────


def resize(im: Image.Image, size: tuple[int, int]) -> Image.Image:
    """以預乘 alpha 縮放，邊緣不會帶出透明處的底色。"""
    return im.convert("RGBa").resize(size, Image.Resampling.LANCZOS).convert("RGBA")


def fit(
    src: Image.Image, size: tuple[int, int], scale: float | None = None, align: str = "center"
) -> Image.Image:
    """等比縮進 size（四周留 1 px 透明，§11 四角 alpha = 0），置中或貼底。"""
    w, h = size
    s = scale if scale is not None else min((w - 2) / src.width, (h - 2) / src.height)
    nw, nh = max(1, round(src.width * s)), max(1, round(src.height * s))
    small = resize(src, (nw, nh))
    canvas = Image.new("RGBA", size, (0, 0, 0, 0))
    x = (w - nw) // 2
    y = (h - nh) // 2 if align == "center" else h - 1 - nh
    canvas.alpha_composite(small, (x, y))
    return canvas


def common_scale(srcs: list[Image.Image], size: tuple[int, int]) -> float:
    """一組影格用同一個縮放比例，大小變化才會留下來。"""
    w, h = size
    return min(min((w - 2) / s.width, (h - 2) / s.height) for s in srcs)


def silhouette(im: Image.Image, rgb: tuple[int, int, int], alpha_scale: float = 1.0) -> Image.Image:
    a = np.array(im)[:, :, 3].astype(np.float32) * alpha_scale
    out = np.zeros((im.height, im.width, 4), np.uint8)
    out[:, :, :3] = rgb
    out[:, :, 3] = np.clip(a, 0, 255).astype(np.uint8)
    return Image.fromarray(out)


def pad(im: Image.Image, size: tuple[int, int]) -> Image.Image:
    canvas = Image.new("RGBA", size, (0, 0, 0, 0))
    canvas.alpha_composite(im, ((size[0] - im.width) // 2, (size[1] - im.height) // 2))
    return canvas


def dilate(alpha: Image.Image, px: int) -> Image.Image:
    for _ in range(px):
        alpha = alpha.filter(ImageFilter.MaxFilter(3))
    return alpha


def ghost(im: Image.Image, length: int) -> Image.Image:
    """SSD 殘影：沿 -x 拖出的半透明影子（前進方向是 +x）。"""
    a = np.array(im).astype(np.float32)
    acc = np.zeros_like(a)
    for i in range(length):
        shifted = np.zeros_like(a)
        shifted[:, : a.shape[1] - i] = a[:, i:]
        acc += shifted * (1 - i / length)
    acc /= sum(1 - i / length for i in range(length))
    acc[:, :, 3] *= 0.55
    return Image.fromarray(np.clip(acc, 0, 255).astype(np.uint8))


PURPLE = (0xB5, 0x7B, 0xFF)
WHITE = (255, 255, 255)
#: 光暈四格的亮度（明 → 中 → 暗 → 中）；每格 150 ms，一圈 0.6 秒（§5、§8 < 3 Hz）
HALO_LEVELS = (1.0, 0.7, 0.4, 0.7)


def halo(body: Image.Image, size: tuple[int, int], level: float) -> Image.Image:
    """沿輪廓外擴的環狀光暈；本體所在處挖空，不會把歪斜的外形蓋成長方形。"""
    a = pad(body, size).getchannel("A")
    glow = np.array(dilate(a, 5).filter(ImageFilter.GaussianBlur(3))).astype(np.float32) * 1.6
    inside = np.array(a).astype(np.float32) / 255
    ring = np.clip(glow, 0, 255) * (1 - inside) * level
    return silhouette(Image.merge("RGBA", (a, a, a, Image.fromarray(ring.astype(np.uint8)))), PURPLE)


def dashed_outline(body: Image.Image, size: tuple[int, int]) -> Image.Image:
    """減少動態時的翻新貨標示：靜態紫色虛線外框（§8）。"""
    a = np.array(pad(body, size).getchannel("A")) > 64
    outer = np.array(dilate(Image.fromarray((a * 255).astype(np.uint8)), 6)) > 0
    inner = np.array(dilate(Image.fromarray((a * 255).astype(np.uint8)), 3)) > 0
    ring = outer & ~inner
    ys, xs = np.mgrid[0 : size[1], 0 : size[0]]
    # 沿周長大致等距：用 x + y 的斜向條紋切成虛線
    dash = ((xs + ys) // 8) % 2 == 0
    out = np.zeros((size[1], size[0], 4), np.uint8)
    out[:, :, :3] = PURPLE
    out[:, :, 3] = np.where(ring & dash, 255, 0)
    return Image.fromarray(out)


SEAT = ((0x4F, 0xC3, 0xF7), (0xF2, 0xC1, 0x4E), (0xFF, 0x8A, 0x65), (0xAE, 0xD5, 0x81))


def recolor_ring(im: Image.Image, seat: int) -> Image.Image:
    """砲台底座只有環是座位 0 的青色；其他座位把青色那一圈換成自己的顏色，保留明暗。"""
    if seat == 0:
        return im.copy()
    arr = np.array(im).astype(np.float32)
    hsv = np.array(im.convert("RGB").convert("HSV")).astype(np.float32)
    hue = hsv[:, :, 0] * 360 / 255
    sat = hsv[:, :, 1] / 255
    val = hsv[:, :, 2] / 255
    # 青色 #4FC3F7 的色相約 199°；權重隨色相距離與飽和度平滑變化，邊緣不會出現硬切
    dist = np.abs(hue - 199)
    w = np.clip(1 - (dist - 18) / 12, 0, 1) * np.clip((sat - 0.18) / 0.15, 0, 1)
    target = np.array(SEAT[seat], np.float32)
    ref_val = 0xF7 / 255
    shade = np.clip(val / ref_val, 0, 1.25)[:, :, None]
    # 環的中心偏白（飽和度低），保留那份亮
    white_mix = np.clip(1 - sat / 0.6, 0, 1)[:, :, None]
    new = target[None, None, :] * shade * (1 - white_mix) + arr[:, :, :3] * white_mix
    arr[:, :, :3] = arr[:, :, :3] * (1 - w[:, :, None]) + np.clip(new, 0, 255) * w[:, :, None]
    return Image.fromarray(arr.astype(np.uint8))


def outline(im: Image.Image, px: int) -> Image.Image:
    """自己的座位：底座外圍一圈白框（§2）。輸出比原圖每邊大 px。"""
    size = (im.width + px * 2, im.height + px * 2)
    a = pad(im, size).getchannel("A")
    a_bin = a.point(lambda v: 255 if v > 64 else 0)
    ring = np.array(dilate(a_bin, px)).astype(np.int32) - np.array(a_bin).astype(np.int32)
    ring = Image.fromarray(np.clip(ring, 0, 255).astype(np.uint8)).filter(ImageFilter.GaussianBlur(0.6))
    return silhouette(Image.merge("RGBA", (a, a, a, ring)), WHITE)


def src(name: str) -> Image.Image:
    return Image.open(SOURCE / f"{name}.png").convert("RGBA")


# ───────────── 可讀性調整（UX 審查 2026-12-09：目標要比背景搶眼，§1、§11）─────────────

CHIP = (0x14, 0x19, 0x1C)
GOLD = (0xF2, 0xC1, 0x4E)


def hsv_arrays(im: Image.Image) -> tuple[np.ndarray, np.ndarray, np.ndarray]:
    """色相（度）、飽和度、明度（0–1）。"""
    hsv = np.array(im.convert("RGB").convert("HSV")).astype(np.float32)
    return hsv[:, :, 0] * 360 / 255, hsv[:, :, 1] / 255, hsv[:, :, 2] / 255


def from_hsv(h: np.ndarray, s: np.ndarray, v: np.ndarray, alpha: np.ndarray) -> Image.Image:
    hsv = np.stack([h / 360 * 255, s * 255, v * 255], axis=2)
    rgb = Image.fromarray(np.clip(hsv, 0, 255).astype(np.uint8), "HSV").convert("RGB")
    return Image.fromarray(np.dstack([np.array(rgb), alpha]).astype(np.uint8))


def lift_pcb(im: Image.Image) -> Image.Image:
    """電路板底色（藍綠）調亮、往綠偏：原圖和背景同色，主體對背景只有 1.2:1。晶片、金手指、標籤不動。"""
    h, s, v = hsv_arrays(im)
    pcb = np.clip(1 - np.abs(h - 178) / 30, 0, 1) * np.clip((s - 0.2) / 0.15, 0, 1)
    h2 = h - 14 * pcb
    v2 = np.clip(v * (1 + 0.85 * pcb), 0, 1)
    return from_hsv(h2, s, v2, np.array(im)[:, :, 3])


def dim_label(im: Image.Image, factor: float) -> Image.Image:
    """白色標籤調暗：記憶卡（最便宜）的白標籤原本是全場最亮的東西，搶走高價目標的注意。"""
    h, s, v = hsv_arrays(im)
    label = np.clip((0.25 - s) / 0.1, 0, 1) * np.clip((v - 0.6) / 0.1, 0, 1)
    return from_hsv(h, s, v * (1 - (1 - factor) * label), np.array(im)[:, :, 3])


def stroke(im: Image.Image, px: int, rgb: tuple[int, int, int]) -> Image.Image:
    """沿輪廓外加一圈實心描邊（輸出同尺寸，呼叫端先留好邊）。"""
    a = im.getchannel("A")
    ring = dilate(a.point(lambda x: 255 if x > 64 else 0), px)
    out = silhouette(Image.merge("RGBA", (ring, ring, ring, ring)), rgb)
    out.alpha_composite(im)
    # 最外一圈維持透明（§11 四角 alpha = 0）：半解析度的小圖描邊會碰到邊
    arr = np.array(out)
    arr[0, :, 3] = arr[-1, :, 3] = arr[:, 0, 3] = arr[:, -1, 3] = 0
    return Image.fromarray(arr)


def target_body(name: str, size: tuple[int, int], k: float) -> Image.Image:
    """目標本體。記憶體、SSD、翻新貨：電路板調亮，加上和記憶卡、Boss 一致的深色描邊。"""
    if name == "card":
        return dim_label(fit(src(name), size), 0.72)
    if name not in ("module", "ssd", "refurb"):
        return fit(src(name), size)
    px = max(1, round(2 * k))
    body = fit(lift_pcb(src(name)), (size[0] - px * 2, size[1] - px * 2))
    return stroke(pad(body, size), px, CHIP)


def bright_shard(im: Image.Image, k: float) -> Image.Image:
    """碎屑：原本是深灰的晶片碎片，飛向擊殺者時看不見（對背景 1.3:1）。提亮並加金色描邊，對齊 moodboard 的亮金碎屑。"""
    h, s, v = hsv_arrays(im)
    lifted = from_hsv(h, s, np.clip(v * 1.6 + 0.08, 0, 1), np.array(im)[:, :, 3])
    return stroke(lifted, max(1, round(1 * k)), GOLD)


def seat_lights(im: Image.Image, seat: int) -> Image.Image:
    """
    座位色除了砲管轉軸的細環，也上到兩側通風條與底部燈條的框（原本是白、灰）：
    原本座位色只占砲台 3–6%，2P 的金又和砲管同色，四座砲台分不出誰是誰。位置用比例框住，只換低飽和的亮處。
    """
    arr = np.array(im).astype(np.float32)
    _, s, v = hsv_arrays(im)
    hh, ww = v.shape
    ys, xs = np.mgrid[0:hh, 0:ww]
    xn, yn = xs / ww, ys / hh
    vents = (((xn > 0.12) & (xn < 0.34)) | ((xn > 0.66) & (xn < 0.88))) & (yn > 0.28) & (yn < 0.68)
    strip = (xn > 0.26) & (xn < 0.74) & (yn > 0.78)
    w = (vents | strip) * np.clip((0.22 - s) / 0.08, 0, 1) * np.clip((v - 0.55) / 0.1, 0, 1)
    target = np.array(SEAT[seat], np.float32)
    shade = np.clip(v / 0.85, 0.55, 1.15)[:, :, None]
    new = np.clip(target[None, None, :] * shade, 0, 255)
    arr[:, :, :3] = arr[:, :, :3] * (1 - w[:, :, None]) + new * w[:, :, None]
    return Image.fromarray(arr.astype(np.uint8))


def calm_board(im: Image.Image) -> Image.Image:
    """
    背景的細線（絲印方框、晶片腳排、四角銅環）壓低對比：原本 2.5–3.6:1，比目標還搶眼，
    右上角的銅環也壓在延遲字底下。保留大範圍的明暗，細節只留 40%。
    """
    base = im.filter(ImageFilter.GaussianBlur(10))
    a = np.array(im).astype(np.float32)
    b = np.array(base).astype(np.float32)
    return Image.fromarray(np.clip(b + (a - b) * 0.4, 0, 255).astype(np.uint8))


#: 四種小目標的 @1x 尺寸（§9）
TARGET_SIZES: dict[str, tuple[int, int]] = {
    "card": (56, 56),
    "module": (128, 40),
    "ssd": (112, 40),
    "refurb": (120, 44),
}


def frames(k: float) -> dict[str, Image.Image]:
    """k = 1（@1x）或 0.5（@0.5x）；每一格都從 source 直接縮，不從 @1x 再縮。"""

    def sz(w: int, h: int) -> tuple[int, int]:
        return (round(w * k), round(h * k))

    f: dict[str, Image.Image] = {}
    for name, (w, h) in TARGET_SIZES.items():
        f[name] = target_body(name, sz(w, h), k)
    for name, (w, h) in {
        "boss": (300, 136),
        "boss-damaged": (300, 136),
        # 風扇孔實測直徑 79–81 px（boss 300×136）；80 剛好蓋住孔緣的柔邊、不壓到銅環
        "fan": (80, 80),
        "turret": (120, 64),
        "barrel": (24, 72),
    }.items():
        f[name] = fit(src(name), sz(w, h))
    for i in range(1, 7):
        # 留 1 px 給金色描邊
        f[f"shard-{i}"] = bright_shard(pad(fit(src(f"shard-{i}"), sz(14, 14)), sz(16, 16)), k)
    for group, n, (w, h), align in (("spark", 4, (12, 12), "center"), ("coin", 6, (24, 24), "center")):
        srcs = [src(f"{group}-{i}") for i in range(1, n + 1)]
        s = common_scale(srcs, sz(w, h))
        for i, im in enumerate(srcs, 1):
            f[f"{group}-{i}"] = fit(im, sz(w, h), s, align)
    flashes = [src("flash-1"), src("flash-2")]
    s = common_scale(flashes, sz(48, 48))
    for i, im in enumerate(flashes, 1):
        f[f"flash-{i}"] = fit(im, sz(48, 48), s, "bottom")

    for name in ("card", "module", "ssd", "refurb", "boss"):
        f[f"{name}-white"] = silhouette(f[name], WHITE)
    f["ssd-ghost"] = ghost(f["ssd"], max(2, round(14 * k)))
    halo_size = sz(140, 64)
    # 光暈的擴張與模糊半徑以像素計：一律在 @1x 算，@0.5x 再縮，兩份看起來才一樣
    refurb_1x = f["refurb"] if k == 1 else target_body("refurb", TARGET_SIZES["refurb"], 1)
    for i, level in enumerate(HALO_LEVELS, 1):
        f[f"refurb-halo-{i}"] = resize(halo(refurb_1x, (140, 64), level), halo_size)
    f["refurb-dash"] = resize(dashed_outline(refurb_1x, (140, 64)), halo_size)
    for seat in range(4):
        f[f"turret-{seat}"] = seat_lights(recolor_ring(f["turret"], seat), seat)
    del f["turret"]
    f["turret-self"] = outline(f["turret-0"], max(2, round(4 * k)))
    return f


def pack(
    fs: dict[str, Image.Image], max_w: int, padding: int = 2
) -> tuple[Image.Image, dict[str, list[int]]]:
    """貨架式打包：依高度排序，一列放滿換下一列。"""
    order = sorted(fs, key=lambda n: (-fs[n].height, -fs[n].width, n))
    x = y = shelf_h = 0
    rects: dict[str, list[int]] = {}
    for n in order:
        w, h = fs[n].size
        if x + w + padding > max_w:
            x, y, shelf_h = 0, y + shelf_h + padding, 0
        rects[n] = [x + padding, y + padding, w, h]
        x += w + padding
        shelf_h = max(shelf_h, h)
    height = y + shelf_h + padding * 2
    height += (-height) % 4
    sheet = Image.new("RGBA", (max_w, height), (0, 0, 0, 0))
    for n, (rx, ry, _, _) in rects.items():
        sheet.alpha_composite(fs[n], (rx, ry))
    return sheet, rects


def atlas_json(
    rects: dict[str, list[int]], image: str, size: tuple[int, int], scale: float
) -> dict[str, object]:
    return {
        "frames": {
            n: {
                "frame": {"x": x, "y": y, "w": w, "h": h},
                "rotated": False,
                "trimmed": False,
                "spriteSourceSize": {"x": 0, "y": 0, "w": w, "h": h},
                "sourceSize": {"w": w, "h": h},
            }
            for n, (x, y, w, h) in sorted(rects.items())
        },
        "meta": {
            "app": "art/tools/memrush.py",
            "image": image,
            "format": "RGBA8888",
            "size": {"w": size[0], "h": size[1]},
            "scale": str(scale),
        },
    }


def save_webp(im: Image.Image, path: Path) -> None:
    """有透明的 WebP：顏色有損、alpha 無損，邊緣 1 px 強制透明（有損 alpha 會在四角留下殘值，§11）。"""
    arr = np.array(im)
    arr[0, :, 3] = arr[-1, :, 3] = 0
    arr[:, 0, 3] = arr[:, -1, 3] = 0
    Image.fromarray(arr).save(path, quality=88, alpha_quality=100, method=6, exact=True)


def build() -> None:
    # 檔名用 atlas-1x 而不是 PixiJS 慣用的 atlas@1x：後者在原始碼裡長得像信箱，會被公開內容掃描擋下
    # （scripts/check-public-patterns.sh）。解析度由圖集 JSON 的 meta.scale 決定，不靠檔名。
    OUT.mkdir(parents=True, exist_ok=True)
    for k, tag, max_w in ((1.0, "1x", 1024), (0.5, "0.5x", 512)):
        fs = frames(k)
        sheet, rects = pack(fs, max_w)
        sheet.save(OUT / f"atlas-{tag}.png", optimize=True)
        data = atlas_json(rects, f"atlas-{tag}.png", sheet.size, k)
        # 縮排 2：web 的 L0 會用 Prettier 檢查 src/ 底下的 JSON，這個寫法輸出就合格，重產不用再格式化
        (OUT / f"atlas-{tag}.json").write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n")
        print(f"atlas-{tag}.png {sheet.width}×{sheet.height}，{len(rects)} 格")
        bg = calm_board(Image.open(SOURCE / "board.png").convert("RGB"))
        bg.resize((round(1600 * k), round(900 * k)), Image.Resampling.LANCZOS).save(
            OUT / f"board-{tag}.webp", quality=82, method=6
        )
        warn = src("warning")
        warn = resize(warn, (round(1600 * k), round(80 * k)))
        save_webp(warn, OUT / f"boss-warning-{tag}.webp")
    emblem = fit(src("emblem"), (640, 200))
    save_webp(emblem, OUT / "logo-emblem.webp")
    print("board、boss-warning、logo-emblem 完成")


# ───────────── check ─────────────

#: 帶發光的特效：亮的半透明邊緣是設計（白熱的芯往外散），不算白邊
GLOW = ("spark-", "flash-", "refurb-halo-", "turret-self", "-white")


def rel_lum(rgb: np.ndarray) -> np.ndarray:
    """WCAG 相對亮度。"""
    c = rgb.astype(np.float64) / 255
    c = np.where(c <= 0.04045, c / 12.92, ((c + 0.055) / 1.055) ** 2.4)
    return 0.2126 * c[..., 0] + 0.7152 * c[..., 1] + 0.0722 * c[..., 2]


def contrast(a: np.ndarray, b: float) -> np.ndarray:
    return (np.maximum(a, b) + 0.05) / (np.minimum(a, b) + 0.05)


#: 可讀性門檻（UX 審查 2026-12-09 量過的；改素材後由 check 守住，不靠人眼）
READABILITY = {
    # 背景細線對底色：最亮的 0.1% 像素也不超過這個比（原本 2.5–3.6:1，比目標搶眼）
    "board_p999": 1.6,
    # 記憶體、SSD、翻新貨的電路板區對背景（核准參考圖約 1.95:1；原本 1.2:1）
    "pcb_min": 1.8,
    # 碎屑邊緣對背景達 3:1 的比例（原本約 11%，飛向擊殺者時看不見）
    "shard_edge_3to1": 0.6,
    # 每座砲台接近自己座位色的像素比例（原本 2.7%，占位版 7–10%）
    "seat_share": 0.06,
}


def check_readability(problems: list[str]) -> None:
    board = np.array(Image.open(OUT / "board-1x.webp").convert("RGB"))
    bl = rel_lum(board)
    med = float(np.median(bl))
    p999 = float(np.percentile(contrast(bl, med), 99.9))
    if p999 > READABILITY["board_p999"]:
        problems.append(f"背景細線太搶眼：p99.9 對比 {p999:.2f}:1 > {READABILITY['board_p999']}")
    data = json.loads((OUT / "atlas-1x.json").read_text())
    sheet = np.array(Image.open(OUT / "atlas-1x.png").convert("RGBA"))

    def frame(name: str) -> np.ndarray:
        r = data["frames"][name]["frame"]
        return sheet[r["y"] : r["y"] + r["h"], r["x"] : r["x"] + r["w"]]

    for name in ("module", "ssd", "refurb"):
        f = frame(name)
        h, s, _ = hsv_arrays(Image.fromarray(f))
        pcb = (f[:, :, 3] > 200) & (np.abs(h - 165) < 25) & (s > 0.25)
        c = float(np.median(contrast(rel_lum(f[:, :, :3]), med)[pcb])) if pcb.any() else 0.0
        if c < READABILITY["pcb_min"]:
            problems.append(f"{name}：電路板對背景 {c:.2f}:1 < {READABILITY['pcb_min']}")
    for i in range(1, 7):
        f = frame(f"shard-{i}")
        a = Image.fromarray(f[:, :, 3])
        edge = (np.array(a) > 128) & ~(np.array(a.filter(ImageFilter.MinFilter(3))) > 128)
        share = float(np.mean(contrast(rel_lum(f[:, :, :3]), med)[edge] >= 3))
        if share < READABILITY["shard_edge_3to1"]:
            problems.append(f"shard-{i}：邊緣達 3:1 的只有 {share:.0%}")
    for seat in range(4):
        f = frame(f"turret-{seat}").astype(np.int32)
        solid = f[:, :, 3] > 128
        near = np.abs(f[:, :, :3] - np.array(SEAT[seat])).sum(axis=2) < 90
        share = float(np.mean(near[solid]))
        if share < READABILITY["seat_share"]:
            problems.append(f"turret-{seat}：座位色只占 {share:.1%}")


def check() -> None:
    problems: list[str] = []
    check_readability(problems)
    for tag, limit in (("1x", 1024), ("0.5x", 512)):
        data = json.loads((OUT / f"atlas-{tag}.json").read_text())
        sheet = np.array(Image.open(OUT / f"atlas-{tag}.png"))
        h, w = sheet.shape[:2]
        if sheet.shape[2] != 4:
            problems.append(f"atlas-{tag}：沒有 alpha 通道")
        if w > 2048 or h > 2048 or w > limit:
            problems.append(f"atlas-{tag}：{w}×{h} 超過上限")
        for name, fr in data["frames"].items():
            r = fr["frame"]
            px = sheet[r["y"] : r["y"] + r["h"], r["x"] : r["x"] + r["w"]]
            a = px[:, :, 3]
            if tag == "1x" and (r["w"] % 2 or r["h"] % 2):
                problems.append(f"{name}：{r['w']}×{r['h']} 不是偶數")
            if any(int(c) != 0 for c in (a[0, 0], a[0, -1], a[-1, 0], a[-1, -1])):
                problems.append(f"{name}-{tag}：四角 alpha 不是 0")
            if not any(name.startswith(g) or name.endswith(g) for g in GLOW):
                # alpha 很低的像素還原預乘後顏色不準，但看不見；只看看得見的那圈邊緣
                edge = (a >= 32) & (a < 160)
                opaque = a == 255
                if edge.sum() > 0 and opaque.sum() > 0:
                    lum = px[:, :, :3].astype(np.float32).mean(axis=2)
                    whitish = (lum[edge] > 225).mean()
                    if whitish > 0.05:
                        problems.append(f"{name}-{tag}：半透明邊緣有 {whitish:.0%} 偏白")
        groups: dict[str, set[tuple[int, int]]] = {}
        for name, fr in data["frames"].items():
            base = name.rsplit("-", 1)[0] if name[-1].isdigit() else name
            groups.setdefault(base, set()).add((fr["frame"]["w"], fr["frame"]["h"]))
        for base, sizes in groups.items():
            if len(sizes) > 1:
                problems.append(f"{base}-{tag}：影格不等寬 {sorted(sizes)}")
    for name, size, alpha in (
        ("board-1x.webp", (1600, 900), False),
        ("board-0.5x.webp", (800, 450), False),
        ("boss-warning-1x.webp", (1600, 80), True),
        ("boss-warning-0.5x.webp", (800, 40), True),
        ("logo-emblem.webp", (640, 200), True),
    ):
        im = Image.open(OUT / name)
        if im.size != size:
            problems.append(f"{name}：{im.size} ≠ {size}")
        if alpha:
            a = np.array(im.convert("RGBA"))[:, :, 3]
            if any(int(c) != 0 for c in (a[0, 0], a[0, -1], a[-1, 0], a[-1, -1])):
                problems.append(f"{name}：四角 alpha 不是 0")
    if problems:
        print("\n".join(problems))
        sys.exit(1)
    print("§11 自動檢查全部通過")


if __name__ == "__main__":
    cmd = sys.argv[1] if len(sys.argv) > 1 else ""
    {"extract": extract, "build": build, "check": check}.get(cmd, lambda: sys.exit(__doc__))()
