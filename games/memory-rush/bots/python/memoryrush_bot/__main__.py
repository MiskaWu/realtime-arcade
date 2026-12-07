"""python -m memoryrush_bot：登入 → 配對 → 打完一局 → 驗種子承諾。

uv run python -m memoryrush_bot --base http://127.0.0.1:8080 --count 1 --assert-commit
"""

from __future__ import annotations

import argparse
import asyncio
import random
import sys
import urllib.error
import urllib.request

from websockets.asyncio.client import connect

from memoryrush.v1 import api_pb2, common_pb2
from memoryrush_bot import protocol
from memoryrush_bot.session import session

HTTP_TIMEOUT = 30  # 配對是長輪詢（等人最多數秒）
ROUND_TIMEOUT = 180  # 一局 93 秒，加上等人與倒數


class APIError(Exception):
    def __init__(self, status: int, code: str) -> None:
        super().__init__(f"HTTP {status} {code}")
        self.status, self.code = status, code


def post(base: str, path: str, body: bytes, bearer: str = "") -> bytes:
    req = urllib.request.Request(base + path, data=body, method="POST")
    req.add_header("Content-Type", "application/x-protobuf")
    req.add_header("Accept", "application/x-protobuf")
    if bearer:
        req.add_header("Authorization", "Bearer " + bearer)
    try:
        with urllib.request.urlopen(req, timeout=HTTP_TIMEOUT) as resp:
            return resp.read()
    except urllib.error.HTTPError as e:
        err = common_pb2.Error()
        err.ParseFromString(e.read())
        raise APIError(e.code, common_pb2.ErrorCode.Name(err.code)) from e


def ws_url(base: str, path: str) -> str:
    if path.startswith(("ws://", "wss://")):
        return path
    return base.replace("https://", "wss://", 1).replace("http://", "ws://", 1) + path


async def play(base: str, name: str, seed: int) -> tuple[protocol.Bot, int | None]:
    login = api_pb2.GuestLoginResponse()
    login.ParseFromString(await asyncio.to_thread(post, base, "/v1/auth/guest", protocol.guest_request(name)))
    join = api_pb2.JoinMatchResponse()
    join.ParseFromString(
        await asyncio.to_thread(post, base, "/v1/match/join", protocol.join_request(), login.access_token)
    )
    bot = protocol.Bot(rng=random.Random(seed))
    async with connect(ws_url(base, join.ws_url), max_size=64 << 10) as ws:
        return bot, await session(ws, join.room_token, bot)


async def run(args: argparse.Namespace) -> int:
    jobs = [play(args.base, f"{args.name}-{i + 1}", args.seed + i) for i in range(args.count)]
    results = await asyncio.wait_for(asyncio.gather(*jobs, return_exceptions=True), ROUND_TIMEOUT)
    failed = False
    for i, r in enumerate(results):
        if isinstance(r, BaseException):
            print(f"bot {i + 1}：失敗 {r!r}", file=sys.stderr)
            failed = True
            continue
        bot, code = r
        ok = bot.result is not None and protocol.commit_ok(bot.result.seed, bot.commit)
        print(
            f"bot {i + 1}：座位 {bot.seat}，開火 {bot.fired}，被拒 {bot.rejected or 0}，"
            f"關線碼 {code}，種子承諾{'相符' if ok else '不符或沒有結算'}"
        )
        if args.assert_commit and (not ok or code != 1000):
            failed = True
    return 1 if failed else 0


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(prog="memoryrush_bot", description=__doc__)
    ap.add_argument("--base", default="http://127.0.0.1:8080", help="伺服器公開埠")
    ap.add_argument("--count", type=int, default=1, help="同時上場幾個 bot（不滿 4 人由伺服器 bot 補位）")
    ap.add_argument("--name", default="py-bot")
    ap.add_argument("--seed", type=int, default=1)
    ap.add_argument("--assert-commit", action="store_true", help="種子承諾不符、沒有結算或非正常關線時以 1 結束")
    return asyncio.run(run(ap.parse_args(argv)))


if __name__ == "__main__":
    sys.exit(main())
