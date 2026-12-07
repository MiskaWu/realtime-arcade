"""一局 WebSocket 對話的收尾：伺服器送完結算就以 1000 關線，同一瞬間的送出失敗不算這局失敗（lessons L-007）。"""

from __future__ import annotations

import asyncio
import random

from websockets.asyncio.client import connect
from websockets.asyncio.server import serve

from memoryrush.v1 import realtime_pb2
from memoryrush_bot import protocol
from memoryrush_bot.session import session

FRAME = realtime_pb2.ServerMessage(frame=realtime_pb2.Frame(tick=1800)).SerializeToString()
RESULT = realtime_pb2.ServerMessage(round_result=realtime_pb2.RoundResult()).SerializeToString()


class GatedSend:
    """第一次送出（Hello）照常；之後的送出等伺服器關完線才真的送，讓「送出碰到已關的連線」每次都發生。"""

    def __init__(self, ws, gate: asyncio.Event) -> None:
        self.ws, self.gate, self.sent = ws, gate, 0

    async def send(self, data: bytes) -> None:
        self.sent += 1
        if self.sent > 1:
            await self.gate.wait()
        await self.ws.send(data)

    def __aiter__(self):
        return self.ws.__aiter__()

    @property
    def close_code(self) -> int | None:
        return self.ws.close_code


async def run_once(close_code: int) -> tuple[protocol.Bot, int | None, int]:
    closed = asyncio.Event()

    async def handler(ws) -> None:
        await ws.recv()  # Hello
        await ws.send(FRAME)
        if close_code == 1000:
            await ws.send(RESULT)
        await ws.close(close_code)
        closed.set()

    async with serve(handler, "127.0.0.1", 0) as server:
        port = next(iter(server.sockets)).getsockname()[1]
        async with connect(f"ws://127.0.0.1:{port}") as ws:
            gated = GatedSend(ws, closed)
            bot = protocol.Bot(rng=random.Random(1))
            bot.maybe_fire = lambda: b"fire"  # 每一幀都想開火
            code = await session(gated, "room-token", bot)
            return bot, code, gated.sent


def test_send_after_server_close_is_normal_end() -> None:
    bot, code, sent = asyncio.run(run_once(1000))
    assert sent >= 2, "測試要真的在關線後送出過"
    assert bot.result is not None
    assert code == 1000


def test_abnormal_close_without_result_is_not_normal() -> None:
    bot, code, _ = asyncio.run(run_once(4008))
    assert bot.result is None
    assert code == 4008
