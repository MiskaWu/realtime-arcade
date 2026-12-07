"""在已連上的 WebSocket 上打完一局（protocol.md §3）。"""

from __future__ import annotations

import asyncio
import time

from websockets.exceptions import ConnectionClosed

from memoryrush_bot import protocol


async def session(ws, room_token: str, bot: protocol.Bot) -> int | None:
    """送 Hello、邊收邊打到伺服器關線為止，回傳關線碼。

    關線一律不丟例外：這一局算不算正常結束，由呼叫端看 bot.result 與關線碼判斷。
    伺服器送完結算就以 1000 關線，同一瞬間送出的開火或心跳會碰到已關的連線；
    送出失敗之後就不再送，只把下行讀完（lessons L-007）。
    """
    await ws.send(protocol.hello(room_token))
    writable = True

    async def send(data: bytes) -> None:
        nonlocal writable
        if not writable:
            return
        try:
            await ws.send(data)
        except ConnectionClosed:
            writable = False

    async def pinger() -> None:
        while writable:
            await asyncio.sleep(2)
            await send(protocol.ping(int(time.time() * 1000)))

    ping_task = asyncio.create_task(pinger())
    try:
        async for data in ws:
            m = protocol.decode(data)
            bot.on_message(m)
            if m.WhichOneof("payload") == "frame" and (fire := bot.maybe_fire()) is not None:
                await send(fire)
    except ConnectionClosed:
        pass  # 異常關線：關線碼留給呼叫端判斷
    finally:
        ping_task.cancel()
    return ws.close_code
