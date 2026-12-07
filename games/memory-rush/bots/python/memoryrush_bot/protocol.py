"""協定的純函式與狀態（不碰網路），單元測試只測這裡。

只用公開協定（games/memory-rush/docs/spec/protocol.md）：這個 bot 是跨語言冒煙，證明 .proto 是唯一的協定來源。
"""

from __future__ import annotations

import hashlib
import random
from dataclasses import dataclass, field

from memoryrush.v1 import api_pb2, common_pb2, realtime_pb2

PROTOCOL_VERSION = 1
ANGLE_UNITS = 4096
FIRE_COOLDOWN = 4
# 座位合法角度（含兩端），與 games/memory-rush/internal/sim/rules.AngleRange 相同（game-rules §4）。
ANGLE_RANGE = ((2162, 3982), (2162, 3982), (114, 1934), (114, 1934))
FIRING_PHASES = (common_pb2.ROOM_PHASE_PLAYING, common_pb2.ROOM_PHASE_BOSS)


def guest_request(name: str) -> bytes:
    return api_pb2.GuestLoginRequest(display_name=name).SerializeToString()


def join_request() -> bytes:
    return api_pb2.JoinMatchRequest(protocol_version=PROTOCOL_VERSION).SerializeToString()


def hello(room_token: str) -> bytes:
    return realtime_pb2.ClientMessage(
        hello=realtime_pb2.Hello(protocol_version=PROTOCOL_VERSION, room_token=room_token, client_build="python-bot")
    ).SerializeToString()


def ping(now_ms: int) -> bytes:
    return realtime_pb2.ClientMessage(ping=realtime_pb2.Ping(client_time_ms=now_ms)).SerializeToString()


def decode(data: bytes) -> realtime_pb2.ServerMessage:
    m = realtime_pb2.ServerMessage()
    m.ParseFromString(data)
    return m


def commit_ok(seed: bytes, commit: bytes) -> bool:
    """RoundResult 公開的 seed 必須對得上 Welcome 先給的 sha256(seed)（game-rules §12）。"""
    return len(seed) == 32 and hashlib.sha256(seed).digest() == commit


@dataclass
class Bot:
    """一位玩家的公開視角：只從伺服器訊息更新，決定何時往哪裡開火。"""

    rng: random.Random
    gap: int = 8  # 兩發之間至少隔幾 tick（≥ FIRE_COOLDOWN）
    bet: int = 1
    seat: int = -1
    commit: bytes = b""
    phase: int = common_pb2.ROOM_PHASE_UNSPECIFIED
    tick: int = 0
    seq: int = 0
    next_fire: int = 0
    fired: int = 0
    rejected: dict[str, int] = field(default_factory=dict)
    result: realtime_pb2.RoundResult | None = None

    def set_seq(self, seq: int) -> None:
        # Snapshot 的 last_client_seq 只能把本地序號往前推，不能蓋掉（lessons L-003）。
        self.seq = max(self.seq, seq)

    def on_message(self, m: realtime_pb2.ServerMessage) -> None:
        kind = m.WhichOneof("payload")
        if kind == "welcome":
            self.seat, self.commit = m.welcome.seat, m.welcome.seed_commit
        elif kind == "snapshot":
            self.tick, self.phase = m.snapshot.tick, m.snapshot.phase
            for p in m.snapshot.players:
                if p.seat == self.seat:
                    self.set_seq(p.last_client_seq)
                    self.next_fire = max(self.next_fire, p.next_fire_tick)
        elif kind == "frame":
            self.tick = m.frame.tick
            for e in m.frame.events:
                if e.WhichOneof("kind") == "phase_changed":
                    self.phase = e.phase_changed.phase
        elif kind == "fire_rejected":
            name = common_pb2.RejectReason.Name(m.fire_rejected.reason)
            self.rejected[name] = self.rejected.get(name, 0) + 1
        elif kind == "round_result":
            self.result = m.round_result

    def maybe_fire(self) -> bytes | None:
        """收到一則 Frame 後呼叫；該開火就回傳要送出的訊息。"""
        if self.seat < 0 or self.phase not in FIRING_PHASES or self.tick < self.next_fire:
            return None
        lo, hi = ANGLE_RANGE[self.seat]
        self.seq += 1
        self.fired += 1
        self.next_fire = self.tick + max(self.gap, FIRE_COOLDOWN)
        return realtime_pb2.ClientMessage(
            fire=realtime_pb2.Fire(
                client_seq=self.seq, angle=self.rng.randint(lo, hi), bet=self.bet, client_tick=self.tick
            )
        ).SerializeToString()
