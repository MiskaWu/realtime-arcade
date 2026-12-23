"""閃光量測（WCAG 2.2 的 2.3.1「三次閃光或低於門檻」；game-rules §12.3「閃光」）。

讀一段逐幀錄影（`NNNNN-<秒>.jpg` 加 `marks.json`），在每個約視野 10 度的區塊裡數一秒內的明暗變化。
三種算法，越後面越嚴：

1. 區塊平均：整個區塊取平均亮度，再數變化。
2. 逐像素：每個像素各自數；任一秒內 25% 以上面積都經歷了 k 次變化，這個區塊就算 k 次（不管是否同時）。
3. 併 3 幀：同一個方向的變化在前後 3 幀內（約 50 ms）蓋到區塊 25% 以上，才算區塊的一次變化；連續同方向只算一次。

變化的定義照 WCAG：相對亮度（sRGB 線性化後 0.2126R + 0.7152G + 0.0722B）一邊變化至少 0.1、較暗的一邊 < 0.8。
逐像素用遲滯追蹤：和上一次變化之後的極值差到 0.1 以上、方向相反，才算一次；同方向的慢慢變亮不重複算。
紅色閃光：線性 R/(R+G+B) ≥ 0.8 的像素取 max(0, R−G−B)×320，門檻 20，同樣的遲滯。
一次閃光是一對變化，所以門檻是任一區塊、任一秒內不超過 6 次變化。

這不是 PEAT 或 Harding 這類正式工具：它們的演算法沒有公開，這裡照公開的定義實作，數字當護欄用。

用法：uv run --project tools/flash python -I tools/flash/flash.py <幀資料夾> <區塊寬> <區塊高>
"""

from __future__ import annotations

import json
import sys
from dataclasses import dataclass
from pathlib import Path

import numpy as np
from numpy.typing import NDArray
from PIL import Image

# 每 2×2 像素平均成一點加快運算；區塊與步長照比例換算。
DOWN = 2
# 區塊的步長（px）。
STRIDE = 8
# 一邊的變化至少多少（相對亮度）、較暗的一邊要低於多少。
STEP = 0.1
DARKER_MAX = 0.8
# 區塊裡至少多少面積同時變化才算。
AREA = 0.25
# 併成一刻的幀數（併 3 幀的算法）。
COALESCE = 3
# 門檻：任一區塊任一秒內最多幾次變化（三次閃光）。
LIMIT = 6
# 紅色閃光的放大倍數與門檻。
RED_SCALE = 320.0
RED_STEP = 20.0

Floats = NDArray[np.float64]
Signs = NDArray[np.int8]
Bools = NDArray[np.bool_]

# 量測報告裡的四段：（名稱、開始的標記、結束的標記、往前與往後放寬的秒數）。沒有那個標記的段不算。
SEGMENTS = (
    ("全程", None, None, 0.0, 0.0),
    ("轉動", "click", "fx", 0.1, 0.0),
    ("慶祝", "fx", None, 0.0, 0.0),
    ("切入", "cutin", "cutinEnd", 0.2, 0.3),
)


@dataclass(frozen=True)
class Peak:
    """某一種算法在一段裡的最大值：任一區塊任一秒內的變化次數，與那個一秒時間窗的起點（和幀的時刻同一個時鐘，秒）。"""

    count: int
    at: float


@dataclass(frozen=True)
class Result:
    """一段的量測結果。"""

    name: str
    frames: int
    start: float
    end: float
    average: Peak
    pixel: Peak
    merged: Peak
    red: Peak

    @property
    def worst(self) -> int:
        return max(self.average.count, self.pixel.count, self.merged.count, self.red.count)

    @property
    def passed(self) -> bool:
        return self.worst <= LIMIT


def load(folder: Path) -> tuple[Floats, Floats]:
    """讀資料夾裡的幀：回傳每幀的時刻（秒）與縮小後的 RGB（0–1）。檔名是 `NNNNN-<秒>.jpg`。"""
    files = sorted(folder.glob("*.jpg"))
    if not files:
        raise ValueError(f"{folder} 裡沒有幀（*.jpg）")
    ts = np.array([float(f.stem.split("-", 1)[1]) for f in files])
    frames = []
    for f in files:
        a = np.asarray(Image.open(f).convert("RGB"), dtype=np.float64) / 255.0
        h, w, _ = a.shape
        a = a[: h - h % DOWN, : w - w % DOWN].reshape(h // DOWN, DOWN, w // DOWN, DOWN, 3).mean(axis=(1, 3))
        frames.append(a)
    return ts, np.stack(frames)


def linear(c: Floats) -> Floats:
    """sRGB 轉線性。"""
    return np.where(c <= 0.04045, c / 12.92, ((c + 0.055) / 1.055) ** 2.4)


def luminance(rgb: Floats) -> Floats:
    lin = linear(rgb)
    return 0.2126 * lin[..., 0] + 0.7152 * lin[..., 1] + 0.0722 * lin[..., 2]


def redness(rgb: Floats) -> Floats:
    """飽和紅的強度：線性 R/(R+G+B) ≥ 0.8 的像素取 max(0, R−G−B)×320，其他是 0。"""
    lin = linear(rgb)
    s = lin.sum(axis=-1) + 1e-6
    return np.where(lin[..., 0] / s >= 0.8, np.maximum(0.0, lin[..., 0] - lin[..., 1] - lin[..., 2]) * RED_SCALE, 0.0)


def transitions(series: Floats, step: float, darker_max: float) -> Signs:
    """series 是 [幀, …]；回傳同形狀的 int8：每個點在哪一幀完成一次上升（1）或下降（−1），其他是 0。"""
    out = np.zeros(series.shape, dtype=np.int8)
    last = np.zeros(series.shape[1:], dtype=np.int8)  # 0 還沒有方向、1 上一次是上升、−1 上一次是下降
    lo = series[0].copy()
    hi = series[0].copy()
    ext = series[0].copy()
    for i in range(1, series.shape[0]):
        v = series[i]
        none = last == 0
        lo = np.where(none, np.minimum(lo, v), lo)
        hi = np.where(none, np.maximum(hi, v), hi)
        up0 = none & (v - lo >= step) & (lo < darker_max)
        dn0 = none & ~up0 & (hi - v >= step) & (v < darker_max)
        up = last == 1
        ext = np.where(up, np.maximum(ext, v), ext)
        dn1 = up & (ext - v >= step) & (v < darker_max)
        dn = last == -1
        ext = np.where(dn, np.minimum(ext, v), ext)
        up1 = dn & (v - ext >= step) & (ext < darker_max)
        rise = up0 | up1
        fall = dn0 | dn1
        out[i] = np.where(rise, 1, np.where(fall, -1, 0))
        last = np.where(rise, 1, np.where(fall, -1, last)).astype(np.int8)
        ext = np.where(rise | fall, v, ext)
    return out


def _window(win_w: int, win_h: int) -> tuple[int, int, int]:
    """區塊在縮小後的畫面上的（高、寬、步長）；陣列是 [列, 行]，所以高在前。"""
    return max(1, win_h // DOWN), max(1, win_w // DOWN), max(1, STRIDE // DOWN)


def _box_sum(a: NDArray[np.int32] | Floats, wh: int, ww: int, st: int) -> Floats:
    """最後兩軸上每個 wh×ww 區塊（步長 st）的總和。"""
    pad = [(0, 0)] * (a.ndim - 2) + [(1, 0), (1, 0)]
    ii = np.pad(a.cumsum(-2).cumsum(-1), pad)
    s = ii[..., wh:, ww:] - ii[..., :-wh, ww:] - ii[..., wh:, :-ww] + ii[..., :-wh, :-ww]
    return s[..., ::st, ::st].astype(np.float64)


def _peak(events: Bools, ts: Floats) -> Peak:
    """events 是 [幀, 區塊…]：任一區塊、任一 1 秒時間窗內最多幾個事件。"""
    cs = np.concatenate([np.zeros((1, *events.shape[1:]), np.int32), np.cumsum(events, axis=0, dtype=np.int32)])
    best = Peak(0, 0.0)
    for i in range(len(ts)):
        j = int(np.searchsorted(ts, ts[i] + 1.0))
        k = int((cs[j] - cs[i]).max())
        if k > best.count:
            best = Peak(k, float(ts[i]))
    return best


def block_average(series: Floats, ts: Floats, win_w: int, win_h: int, step: float, darker_max: float) -> Peak:
    """算法 1：區塊先取平均再數變化。"""
    wh, ww, st = _window(win_w, win_h)
    means = _box_sum(series, wh, ww, st) / (wh * ww)
    return _peak(transitions(means, step, darker_max) != 0, ts)


def per_pixel(tr: Signs, ts: Floats, win_w: int, win_h: int) -> Peak:
    """算法 2：任一秒內，區塊裡 25% 以上的像素各自經歷了 k 次變化（不管是否同時），這個區塊就算 k 次。"""
    wh, ww, st = _window(win_w, win_h)
    changed = tr != 0
    cs = np.concatenate([np.zeros((1, *changed.shape[1:]), np.int32), np.cumsum(changed, axis=0, dtype=np.int32)])
    best = Peak(0, 0.0)
    for i in range(len(ts)):
        j = int(np.searchsorted(ts, ts[i] + 1.0))
        counts = cs[j] - cs[i + 1] if j > i + 1 else np.zeros(changed.shape[1:], np.int32)
        top = int(counts.max())
        for k in range(top, best.count, -1):
            area = _box_sum((counts >= k).astype(np.int32), wh, ww, st) / (wh * ww)
            if area.max() >= AREA:
                best = Peak(k, float(ts[i]))
                break
    return best


def merged(tr: Signs, ts: Floats, win_w: int, win_h: int, coalesce: int = COALESCE) -> Peak:
    """算法 3：同一個方向的變化在前後 coalesce 幀內蓋到區塊 25% 以上，才是區塊的一次變化；連續同方向只算一次。

    每一幀的變化只算一次：區塊記下上一次算進去的那一幀，之後只看那一幀以後的變化。最早在記錄夾裡的寫法每一刻都重看前
    coalesce 幀，同一批變化會在下一刻再算一次（只亮一幀就暗回去數成 4 次）。面積是「這段期間變過的像素」的聯集：
    同一個像素在期間裡變了兩次也只佔一份面積，所以結果不會比最早的寫法多。
    """
    wh, ww, st = _window(win_w, win_h)
    size = float(wh * ww)
    never = np.iinfo(np.int64).min
    rose = np.full(tr.shape[1:], never, np.int64)  # 每個像素最近一次上升在哪一幀
    fell = np.full(tr.shape[1:], never, np.int64)
    blocks = _box_sum(np.zeros(tr.shape[1:], np.int32), wh, ww, st).shape
    used = np.full(blocks, -1, np.int64)  # 每個區塊上一次算進去的幀
    last = np.zeros(blocks, np.int8)
    events = []
    for i in range(len(tr)):
        rose = np.where(tr[i] == 1, i, rose)
        fell = np.where(tr[i] == -1, i, fell)
        first = max(0, i - coalesce + 1)
        start = np.maximum(first, used + 1)  # 每個區塊從哪一幀起算：上一次算進去之後
        up = np.zeros(blocks)
        dn = np.zeros(blocks)
        for s in range(first, i + 1):
            # 從第 s 幀到現在變過的像素佔區塊多少
            pick = start == s
            up = np.where(pick, _box_sum((rose >= s).astype(np.int32), wh, ww, st) / size, up)
            dn = np.where(pick, _box_sum((fell >= s).astype(np.int32), wh, ww, st) / size, dn)
        new_up = (up >= AREA) & (last != 1)
        new_dn = (dn >= AREA) & ~new_up & (last != -1)
        hit = new_up | new_dn
        events.append(hit)
        used = np.where(hit, i, used)
        last = np.where(new_up, 1, np.where(new_dn, -1, last)).astype(np.int8)
    return _peak(np.stack(events), ts)


def measure_frames(name: str, ts: Floats, rgb: Floats, win_w: int, win_h: int) -> Result:
    """一段幀的四個數字：區塊平均、逐像素、併 3 幀、紅色（區塊平均）。"""
    lum = luminance(rgb)
    tr = transitions(lum, STEP, DARKER_MAX)
    return Result(
        name=name,
        frames=len(ts),
        start=float(ts[0]),
        end=float(ts[-1]),
        average=block_average(lum, ts, win_w, win_h, STEP, DARKER_MAX),
        pixel=per_pixel(tr, ts, win_w, win_h),
        merged=merged(tr, ts, win_w, win_h),
        red=block_average(redness(rgb), ts, win_w, win_h, RED_STEP, 1e9),
    )


def measure(folder: Path, win_w: int, win_h: int) -> tuple[list[Result], float]:
    """量一個錄影資料夾：全程，以及 marks.json 有標記的轉動、慶祝、切入三段。

    另外回傳報告的時間原點：按下旋轉的那一刻，沒有標記就是第一幀。
    """
    ts, rgb = load(folder)
    marks_file = folder / "marks.json"
    marks: dict[str, float] = json.loads(marks_file.read_text()) if marks_file.exists() else {}
    out = []
    for name, begin, until, before, after in SEGMENTS:
        if begin is not None and begin not in marks:
            continue
        lo = marks[begin] - before if begin is not None else -np.inf
        hi = marks[until] + after if until is not None and until in marks else np.inf
        k = np.nonzero((ts >= lo) & (ts < hi))[0]
        if len(k) < 5:
            continue
        out.append(measure_frames(name, ts[k], rgb[k], win_w, win_h))
    return out, marks.get("click", float(ts[0]))


def report(folder: Path, results: list[Result], origin: float) -> str:
    """每段一行；時刻從 origin（按下旋轉）起算。"""

    def rel(p: Peak) -> str:
        return f"{p.at - origin:.1f}s" if p.count else "-"

    span = results[0].end - results[0].start
    fps = results[0].frames / span
    lines = [f"{folder.name}：{results[0].frames} 幀、每秒 {fps:.0f} 幀；門檻 ≤ {LIMIT} 次變化（三次閃光）"]
    for r in results:
        lines.append(
            f"  {r.name}（{r.start - origin:.1f}–{r.end - origin:.1f}s，{r.frames} 幀）："
            f"區塊平均 {r.average.count}（{rel(r.average)}）｜逐像素 {r.pixel.count}（{rel(r.pixel)}）｜"
            f"併 {COALESCE} 幀 {r.merged.count}（{rel(r.merged)}）｜紅 {r.red.count}："
            f"{'通過' if r.passed else '不通過'}"
        )
    return "\n".join(lines)


def main(argv: list[str]) -> int:
    if len(argv) != 4:
        print(__doc__.strip().splitlines()[-1], file=sys.stderr)
        return 2
    folder, win_w, win_h = Path(argv[1]), int(argv[2]), int(argv[3])
    results, origin = measure(folder, win_w, win_h)
    if not results:
        print(f"{folder}：幀太少（不到 5 幀），量不出來", file=sys.stderr)
        return 2
    print(report(folder, results, origin))
    return 0 if all(r.passed for r in results) else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
