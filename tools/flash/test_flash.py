"""閃光量測的自我測試：用合成的幀確認三種算法各自抓得到該抓的、放得過該放的（驗收 c-slots-fx F22）。"""

import json
from pathlib import Path

import numpy as np
import pytest
from PIL import Image

import flash

FPS = 60
SIZE = 64  # 合成畫面 64×64 px
WIN = 32  # 區塊 32×32 px


def clock(n: int) -> np.ndarray:
    return 1000.0 + np.arange(n) / FPS


def frames(levels: list[float], mask: np.ndarray | None = None, color=(1.0, 1.0, 1.0)) -> np.ndarray:
    """每一幀把 mask 裡的像素設成 color×亮度（sRGB 0–1），其他是黑。

    回傳縮小後的 [幀, 高, 寬, 3]，和 flash.load 一樣。
    """
    if mask is None:
        mask = np.ones((SIZE // flash.DOWN, SIZE // flash.DOWN), bool)
    out = np.zeros((len(levels), *mask.shape, 3))
    for i, v in enumerate(levels):
        out[i][mask] = np.array(color) * v
    return out


def square(n: int, period: int) -> list[float]:
    """亮暗交替：每 period 幀換一次。"""
    return [1.0 if (i // period) % 2 == 0 else 0.0 for i in range(n)]


def test_whole_screen_flashing_fails_every_method():
    n = 90  # 1.5 秒；每 3 幀換一次是每秒 20 次變化
    r = flash.measure_frames("快閃", clock(n), frames(square(n, 3)), WIN, WIN)
    assert r.average.count > flash.LIMIT
    assert r.pixel.count > flash.LIMIT
    assert r.merged.count > flash.LIMIT
    assert not r.passed


def test_one_slow_change_passes():
    n = 120
    levels = [0.0] * 30 + [1.0] * (n - 30)
    r = flash.measure_frames("一次", clock(n), frames(levels), WIN, WIN)
    assert (r.average.count, r.pixel.count, r.merged.count) == (1, 1, 1)
    assert r.passed


def test_slow_ramp_counts_once():
    """慢慢變亮只算一次上升：遲滯只在方向相反時才算下一次。"""
    n = 120
    r = flash.measure_frames("漸亮", clock(n), frames([i / (n - 1) for i in range(n)]), WIN, WIN)
    assert (r.average.count, r.pixel.count, r.merged.count) == (1, 1, 1)


def test_one_frame_spike_is_two_changes():
    """只亮一幀就暗回去：一上一下兩次變化。下降要和剛升上去的那一幀比，不是和更早的低點比。"""
    n = 90
    levels = [0.0] * 30 + [1.0] + [0.0] * (n - 31)
    r = flash.measure_frames("一幀", clock(n), frames(levels), WIN, WIN)
    assert (r.average.count, r.pixel.count, r.merged.count) == (2, 2, 2)


@pytest.mark.parametrize(("gap", "want"), [(2, 1), (flash.COALESCE * 3, 0)])
def test_merged_joins_changes_only_within_a_few_frames(gap: int, want: int):
    """兩塊各佔區塊 20% 的畫面先後變亮：相隔 2 幀併成同一刻（合起來 40%，算一次），相隔久了各自不到 25%，不算。"""
    n = 90
    half = SIZE // flash.DOWN
    a = np.zeros((half, half), bool)
    b = np.zeros((half, half), bool)
    a[:, :3] = True  # 每個 16×16 的區塊裡約 19%
    b[:, 3:6] = True
    rgb = frames([0.0] * 30 + [1.0] * (n - 30), a) + frames([0.0] * (30 + gap) + [1.0] * (n - 30 - gap), b)
    r = flash.measure_frames("先後", clock(n), rgb, WIN, WIN)
    assert r.merged.count == want


def test_block_is_width_by_height():
    """區塊照「寬×高」：直拿的區塊是瘦高的。一條直的窄帶在瘦高的區塊裡佔一半，在轉成橫的區塊裡不到 25%。"""
    n = 90
    half = SIZE // flash.DOWN
    stripe = np.zeros((half, half), bool)
    stripe[:, :4] = True  # 8 px 寬、整個畫面高
    rgb = frames(square(n, 3), stripe)
    tall = flash.measure_frames("瘦高", clock(n), rgb, 16, 48)
    wide = flash.measure_frames("扁寬", clock(n), rgb, 48, 16)
    assert tall.pixel.count > flash.LIMIT
    assert tall.merged.count > flash.LIMIT
    assert (wide.pixel.count, wide.merged.count) == (0, 0)


def test_small_area_is_ignored():
    """只有一小塊（約 5% 的區塊面積）在快閃：不到 25%，三種算法都不算。"""
    n = 90
    mask = np.zeros((SIZE // flash.DOWN, SIZE // flash.DOWN), bool)
    mask[:3, :3] = True
    r = flash.measure_frames("小塊", clock(n), frames(square(n, 3), mask), WIN, WIN)
    assert (r.average.count, r.pixel.count, r.merged.count) == (0, 0, 0)


def test_out_of_phase_flicker_hides_from_average_but_not_per_pixel():
    """一半的像素亮、一半暗，輪流交換：區塊平均不變（算法 1 看不到），逐像素每一點都在閃（算法 2 抓得到）。"""
    n = 90
    half = SIZE // flash.DOWN
    a = np.zeros((half, half), bool)
    a[::2] = True
    lit = frames(square(n, 4), a) + frames([1.0 - v for v in square(n, 4)], ~a)
    r = flash.measure_frames("交錯", clock(n), lit, WIN, WIN)
    assert r.average.count == 0
    assert r.pixel.count > flash.LIMIT
    assert r.merged.count > flash.LIMIT


def test_red_flashing_is_counted():
    n = 90
    r = flash.measure_frames("紅", clock(n), frames(square(n, 3), color=(1.0, 0.0, 0.0)), WIN, WIN)
    assert r.red.count > flash.LIMIT
    white = flash.measure_frames("白", clock(n), frames(square(n, 3)), WIN, WIN)
    assert white.red.count == 0


def write(folder: Path, rgb: np.ndarray, ts: np.ndarray, marks: dict[str, float]) -> None:
    folder.mkdir()
    for i, (f, t) in enumerate(zip(rgb, ts, strict=True)):
        big = np.repeat(np.repeat(f, flash.DOWN, axis=0), flash.DOWN, axis=1)
        Image.fromarray((big * 255).round().astype(np.uint8)).save(folder / f"{i:05d}-{t:.6f}.jpg", quality=95)
    (folder / "marks.json").write_text(json.dumps(marks))


def test_measure_reads_a_recording_and_splits_segments(tmp_path: Path, capsys: pytest.CaptureFixture[str]):
    """從錄影資料夾量：轉動那段安靜、慶祝那段快閃；報告分段，結束碼照有沒有超標。"""
    n = 180
    ts = clock(n)
    levels = [0.0] * 90 + square(90, 3)
    folder = tmp_path / "top-desktop"
    write(folder, frames(levels), ts, {"click": float(ts[5]), "fx": float(ts[90])})
    results, origin = flash.measure(folder, WIN, WIN)
    by = {r.name: r for r in results}
    assert set(by) == {"全程", "轉動", "慶祝"}
    assert by["轉動"].passed
    assert not by["慶祝"].passed
    assert by["慶祝"].merged.at >= float(ts[90])
    assert origin == float(ts[5])
    assert flash.main(["flash.py", str(folder), str(WIN), str(WIN)]) == 1
    out = capsys.readouterr().out
    assert "慶祝" in out and "不通過" in out


def test_measure_rejects_an_empty_folder(tmp_path: Path):
    with pytest.raises(ValueError, match="沒有幀"):
        flash.measure(tmp_path, WIN, WIN)
