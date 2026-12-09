"""百家樂素材後製（games/baccarat/docs/art-direction.md §8–§10）。

三段：
  extract  從 easel 的原圖（art/<素材>/v<N>.png，只在擁有者本機）裁出絨布、籌碼與牌背，清掉生成時留下的淡殘影、
           把不透明處補滿到 255，存成 art/baccarat/source/<名稱>.png（進版控；最多 4 倍於 @1x）。
  build    從 source 縮到 §8 的尺寸（畫面用 2 倍，手機與桌機都夠銳利），絨布的平均色校到 §2 色票，
           輸出 WebP 到 games/baccarat/web/src/assets/。
  check    §10 可以機器檢查的項目：尺寸與偶數、透明與四角、白邊、絨布平均色與色票的色差、
           白字在絨布最亮處的對比、檔案大小。

用法（repo 根目錄）：uv run --project art/tools python art/tools/baccarat.py {extract|build|check}
"""

from __future__ import annotations

import json
import sys
from dataclasses import dataclass
from pathlib import Path

import numpy as np
from PIL import Image

REPO = Path(__file__).resolve().parents[2]
EASEL = REPO / "art"
SOURCE = REPO / "art" / "baccarat" / "source"
OUT = REPO / "games" / "baccarat" / "web" / "src" / "assets"

# §2 色票（與 art/styles/baccarat/tokens.json 相同；check 會比對兩邊）
FELT = {
    "felt-player": (0x1B, 0x3A, 0x7A),
    "felt-banker": (0x7A, 0x16, 0x26),
    "felt-tie": (0x0F, 0x5A, 0x3A),
}
TEXT = (0xF1, 0xF5, 0xF9)

# ───────────── extract ─────────────


@dataclass(frozen=True)
class Cut:
    """從一張 easel 原圖裁出的一組物件。"""

    asset: str
    version: int
    #: 依閱讀順序（逐列、列內由左到右）對應的名稱
    names: tuple[str, ...]
    #: 各物件 @1x 的尺寸（決定 source 最多保留多大：4 倍）
    size: tuple[int, int]
    #: 不透明的原圖（絨布）用亮度找物件，不看 alpha
    opaque: bool = False
    #: alpha 低於這個值視為生成殘影、清成 0
    floor: int = 24
    #: 同一列裡兩個物件之間至少隔多少空白像素才算分開
    gap: int = 40
    #: 只留面積最大的 N 個物件（原圖有游離小點時用）
    keep: int | None = None
    #: 不透明的物件往內縮幾像素，避開邊緣的過渡色
    inset: int = 0


CUTS: tuple[Cut, ...] = (
    Cut("bac-felt-sheet", 1, ("felt-player", "felt-banker", "felt-tie"), (128, 128), opaque=True, inset=12),
    Cut("bac-chips", 1, ("chip-20", "chip-100", "chip-500", "chip-1000"), (68, 68)),
    Cut("bac-card-back", 1, ("card-back",), (132, 185), keep=1),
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


def extract() -> None:
    SOURCE.mkdir(parents=True, exist_ok=True)
    for cut in CUTS:
        im = load_rgba(EASEL / cut.asset / f"v{cut.version}.png")
        if cut.opaque:
            mask = im[:, :, :3].max(axis=2) > 16
        else:
            im[:, :, 3] = clean_alpha(im[:, :, 3], cut.floor)
            im[im[:, :, 3] == 0, :3] = 0
            mask = im[:, :, 3] > 0
        boxes = split(mask, cut.gap)
        if cut.keep is not None:
            boxes = sorted(boxes, key=lambda b: (b[2] - b[0]) * (b[3] - b[1]), reverse=True)[: cut.keep]
        if len(boxes) != len(cut.names):
            sys.exit(f"{cut.asset} v{cut.version}：切出 {len(boxes)} 個物件，預期 {len(cut.names)} 個")
        cap = (cut.size[0] * 4, cut.size[1] * 4)
        for name, (x0, y0, x1, y1) in zip(cut.names, boxes, strict=True):
            if cut.opaque:
                m = -cut.inset
                crop = Image.fromarray(im[:, :, :3]).crop((x0 - m, y0 - m, x1 + m, y1 + m))
                side = min(crop.width, crop.height)
                crop = crop.crop((0, 0, side, side))
            else:
                m = 2
                crop = Image.fromarray(im).crop((x0 - m, y0 - m, x1 + m, y1 + m))
            scale = min(1.0, cap[0] / crop.width, cap[1] / crop.height)
            if scale < 1.0:
                size = (round(crop.width * scale), round(crop.height * scale))
                crop = crop.resize(size, Image.Resampling.LANCZOS) if cut.opaque else resize(crop, size)
            crop.save(SOURCE / f"{name}.png", optimize=True)
            print(f"source/{name}.png {crop.width}×{crop.height}（{cut.asset} v{cut.version}）")


# ───────────── build ─────────────

#: 輸出尺寸：畫面上最大顯示尺寸的 2 倍（桌機籌碼 68 px、桌機牌 132×185 px）。絨布用 cover 鋪滿押注區。
SIZES: dict[str, tuple[int, int]] = {
    "felt-player": (512, 512),
    "felt-banker": (512, 512),
    "felt-tie": (512, 512),
    "chip-20": (144, 144),
    "chip-100": (144, 144),
    "chip-500": (144, 144),
    "chip-1000": (144, 144),
    "card-back": (264, 370),
}


def to_token(im: Image.Image, rgb: tuple[int, int, int]) -> Image.Image:
    """把絨布的平均色平移到色票，紋理（與平均的差）不變。"""
    a = np.array(im.convert("RGB")).astype(np.float32)
    a += np.array(rgb, dtype=np.float32) - a.reshape(-1, 3).mean(axis=0)
    return Image.fromarray(np.clip(np.rint(a), 0, 255).astype(np.uint8))


def fit_alpha(im: Image.Image, size: tuple[int, int]) -> Image.Image:
    """等比縮進 size（留 2 px 透明邊），置中。"""
    inner = (size[0] - 4, size[1] - 4)
    s = min(inner[0] / im.width, inner[1] / im.height)
    body = resize(im, (round(im.width * s), round(im.height * s)))
    canvas = Image.new("RGBA", size, (0, 0, 0, 0))
    canvas.alpha_composite(body, ((size[0] - body.width) // 2, (size[1] - body.height) // 2))
    return canvas


#: 有損 WebP 的品質。牌背的細菱格最吃檔案大小，壓低一點留 40 KB 上限的餘裕（88 時 39.6 KB）。
QUALITY = {"card-back": 80}


def save_webp(im: Image.Image, path: Path) -> None:
    q = QUALITY.get(path.stem, 88)
    if im.mode == "RGBA":
        # 透明度無損，邊緣一定是 0（WebP 的有損 alpha 會在角落留下 1–3 的殘值）
        a = np.array(im)
        a[a[:, :, 3] == 0, :3] = 0
        Image.fromarray(a).save(path, "WEBP", quality=q, alpha_quality=100, method=6)
    else:
        im.save(path, "WEBP", quality=80, method=6)


def build() -> None:
    OUT.mkdir(parents=True, exist_ok=True)
    for name, size in SIZES.items():
        src = Image.open(SOURCE / f"{name}.png")
        if name in FELT:
            im = to_token(src.convert("RGB").resize(size, Image.Resampling.LANCZOS), FELT[name])
        else:
            im = fit_alpha(src.convert("RGBA"), size)
        save_webp(im, OUT / f"{name}.webp")
        print(f"assets/{name}.webp {size[0]}×{size[1]} {(OUT / f'{name}.webp').stat().st_size // 1024} KB")


# ───────────── check ─────────────

#: 色票與絨布平均色的色差上限（CIE76 ΔE）、白字對絨布最亮 1% 的對比下限（WCAG AA 一般字）、單檔大小上限
LIMITS = {"delta_e": 10.0, "text_on_felt": 4.5, "felt_kb": 160, "sprite_kb": 40}


def rel_lum(rgb: np.ndarray) -> np.ndarray:
    c = rgb.astype(np.float64) / 255
    c = np.where(c <= 0.04045, c / 12.92, ((c + 0.055) / 1.055) ** 2.4)
    return 0.2126 * c[..., 0] + 0.7152 * c[..., 1] + 0.0722 * c[..., 2]


def lab(rgb: np.ndarray) -> np.ndarray:
    c = rgb.astype(np.float64) / 255
    c = np.where(c <= 0.04045, c / 12.92, ((c + 0.055) / 1.055) ** 2.4)
    m = np.array([[0.4124, 0.3576, 0.1805], [0.2126, 0.7152, 0.0722], [0.0193, 0.1192, 0.9505]])
    xyz = c @ m.T / np.array([0.95047, 1.0, 1.08883])
    f = np.where(xyz > 0.008856, np.cbrt(xyz), 7.787 * xyz + 16 / 116)
    return np.stack([116 * f[..., 1] - 16, 500 * (f[..., 0] - f[..., 1]), 200 * (f[..., 1] - f[..., 2])], -1)


def white_halo(a: np.ndarray) -> float:
    """半透明邊緣裡，比 5×5 鄰近實心像素平均亮 40 以上、而且本身偏白（> 200）的比例。

    籌碼的白嵌片與牌背的米白邊本來就是白的，所以不能只看邊緣亮不亮，要和旁邊的實心處比。
    """
    lum = a[:, :, :3].astype(np.float32).mean(axis=2)
    solid = (a[:, :, 3] == 255).astype(np.float32)
    pad = 2
    lw = np.lib.stride_tricks.sliding_window_view(np.pad(lum * solid, pad), (5, 5)).sum(axis=(2, 3))
    nw = np.lib.stride_tricks.sliding_window_view(np.pad(solid, pad), (5, 5)).sum(axis=(2, 3))
    edge = (a[:, :, 3] >= 32) & (a[:, :, 3] < 160) & (nw > 0)
    if not edge.any():
        return 0.0
    near = lw[edge] / nw[edge]
    return float(((lum[edge] > near + 40) & (lum[edge] > 200)).mean())


def check() -> None:
    problems: list[str] = []
    tokens = json.loads((REPO / "art" / "styles" / "baccarat" / "tokens.json").read_text())["color"]
    for name, key in (("felt-player", "feltPlayer"), ("felt-banker", "feltBanker"), ("felt-tie", "feltTie")):
        want = "#{:02X}{:02X}{:02X}".format(*FELT[name])
        if tokens[key].upper() != want:
            problems.append(f"{name}：腳本的色票 {want} 與 tokens.json 的 {tokens[key]} 不同")
    text_lum = float(rel_lum(np.array(TEXT)))
    for name, size in SIZES.items():
        path = OUT / f"{name}.webp"
        im = Image.open(path)
        kb = path.stat().st_size / 1024
        if im.size != size:
            problems.append(f"{name}：{im.size} ≠ {size}")
        if size[0] % 2 or size[1] % 2:
            problems.append(f"{name}：{size} 不是偶數")
        if name in FELT:
            px = np.array(im.convert("RGB")).reshape(-1, 3)
            de = float(np.linalg.norm(lab(px.mean(axis=0)) - lab(np.array(FELT[name]))))
            if de >= LIMITS["delta_e"]:
                problems.append(f"{name}：平均色與色票差 ΔE {de:.1f}")
            bright = float(np.percentile(rel_lum(px), 99))
            c = (text_lum + 0.05) / (bright + 0.05)
            if c < LIMITS["text_on_felt"]:
                problems.append(f"{name}：白字對最亮 1% 只有 {c:.2f}:1")
            if kb > LIMITS["felt_kb"]:
                problems.append(f"{name}：{kb:.0f} KB 超過 {LIMITS['felt_kb']} KB")
            continue
        a = np.array(im.convert("RGBA"))
        if im.mode != "RGBA":
            problems.append(f"{name}：沒有 alpha 通道")
        alpha = a[:, :, 3]
        if any(int(v) != 0 for v in (alpha[0, 0], alpha[0, -1], alpha[-1, 0], alpha[-1, -1])):
            problems.append(f"{name}：四角 alpha 不是 0")
        halo = white_halo(a)
        if halo > 0.05:
            problems.append(f"{name}：半透明邊緣有 {halo:.0%} 比旁邊的實心處亮出一截（白邊）")
        if kb > LIMITS["sprite_kb"]:
            problems.append(f"{name}：{kb:.0f} KB 超過 {LIMITS['sprite_kb']} KB")
    if problems:
        print("\n".join(problems))
        sys.exit(1)
    print("§10 自動檢查全部通過")


if __name__ == "__main__":
    cmd = sys.argv[1] if len(sys.argv) > 1 else ""
    {"extract": extract, "build": build, "check": check}.get(cmd, lambda: sys.exit(__doc__))()
