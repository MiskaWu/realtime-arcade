from memoryrush.v1 import common_pb2 as _common_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ClientMessage(_message.Message):
    __slots__ = ()
    HELLO_FIELD_NUMBER: _ClassVar[int]
    FIRE_FIELD_NUMBER: _ClassVar[int]
    PING_FIELD_NUMBER: _ClassVar[int]
    hello: Hello
    fire: Fire
    ping: Ping
    def __init__(self, hello: _Optional[_Union[Hello, _Mapping]] = ..., fire: _Optional[_Union[Fire, _Mapping]] = ..., ping: _Optional[_Union[Ping, _Mapping]] = ...) -> None: ...

class Hello(_message.Message):
    __slots__ = ()
    PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    ROOM_TOKEN_FIELD_NUMBER: _ClassVar[int]
    LAST_SEEN_TICK_FIELD_NUMBER: _ClassVar[int]
    CLIENT_BUILD_FIELD_NUMBER: _ClassVar[int]
    protocol_version: int
    room_token: str
    last_seen_tick: int
    client_build: str
    def __init__(self, protocol_version: _Optional[int] = ..., room_token: _Optional[str] = ..., last_seen_tick: _Optional[int] = ..., client_build: _Optional[str] = ...) -> None: ...

class Fire(_message.Message):
    __slots__ = ()
    CLIENT_SEQ_FIELD_NUMBER: _ClassVar[int]
    ANGLE_FIELD_NUMBER: _ClassVar[int]
    BET_FIELD_NUMBER: _ClassVar[int]
    CLIENT_TICK_FIELD_NUMBER: _ClassVar[int]
    client_seq: int
    angle: int
    bet: int
    client_tick: int
    def __init__(self, client_seq: _Optional[int] = ..., angle: _Optional[int] = ..., bet: _Optional[int] = ..., client_tick: _Optional[int] = ...) -> None: ...

class Ping(_message.Message):
    __slots__ = ()
    CLIENT_TIME_MS_FIELD_NUMBER: _ClassVar[int]
    client_time_ms: int
    def __init__(self, client_time_ms: _Optional[int] = ...) -> None: ...

class ServerMessage(_message.Message):
    __slots__ = ()
    WELCOME_FIELD_NUMBER: _ClassVar[int]
    FRAME_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    FIRE_REJECTED_FIELD_NUMBER: _ClassVar[int]
    PONG_FIELD_NUMBER: _ClassVar[int]
    ROUND_RESULT_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    welcome: Welcome
    frame: Frame
    snapshot: Snapshot
    fire_rejected: FireRejected
    pong: Pong
    round_result: RoundResult
    error: _common_pb2.Error
    def __init__(self, welcome: _Optional[_Union[Welcome, _Mapping]] = ..., frame: _Optional[_Union[Frame, _Mapping]] = ..., snapshot: _Optional[_Union[Snapshot, _Mapping]] = ..., fire_rejected: _Optional[_Union[FireRejected, _Mapping]] = ..., pong: _Optional[_Union[Pong, _Mapping]] = ..., round_result: _Optional[_Union[RoundResult, _Mapping]] = ..., error: _Optional[_Union[_common_pb2.Error, _Mapping]] = ...) -> None: ...

class Welcome(_message.Message):
    __slots__ = ()
    PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    RULES_VERSION_FIELD_NUMBER: _ClassVar[int]
    ROOM_ID_FIELD_NUMBER: _ClassVar[int]
    MATCH_ID_FIELD_NUMBER: _ClassVar[int]
    SEAT_FIELD_NUMBER: _ClassVar[int]
    SEED_COMMIT_FIELD_NUMBER: _ClassVar[int]
    TICK_RATE_HZ_FIELD_NUMBER: _ClassVar[int]
    ROUND_TICKS_FIELD_NUMBER: _ClassVar[int]
    BOSS_TICK_FIELD_NUMBER: _ClassVar[int]
    SERVER_BUILD_FIELD_NUMBER: _ClassVar[int]
    protocol_version: int
    rules_version: int
    room_id: str
    match_id: str
    seat: int
    seed_commit: bytes
    tick_rate_hz: int
    round_ticks: int
    boss_tick: int
    server_build: str
    def __init__(self, protocol_version: _Optional[int] = ..., rules_version: _Optional[int] = ..., room_id: _Optional[str] = ..., match_id: _Optional[str] = ..., seat: _Optional[int] = ..., seed_commit: _Optional[bytes] = ..., tick_rate_hz: _Optional[int] = ..., round_ticks: _Optional[int] = ..., boss_tick: _Optional[int] = ..., server_build: _Optional[str] = ...) -> None: ...

class Frame(_message.Message):
    __slots__ = ()
    TICK_FIELD_NUMBER: _ClassVar[int]
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    PRICES_FIELD_NUMBER: _ClassVar[int]
    tick: int
    events: _containers.RepeatedCompositeFieldContainer[Event]
    prices: _containers.RepeatedScalarFieldContainer[int]
    def __init__(self, tick: _Optional[int] = ..., events: _Optional[_Iterable[_Union[Event, _Mapping]]] = ..., prices: _Optional[_Iterable[int]] = ...) -> None: ...

class Event(_message.Message):
    __slots__ = ()
    BULLET_FIRED_FIELD_NUMBER: _ClassVar[int]
    SPAWNED_FIELD_NUMBER: _ClassVar[int]
    HIT_FIELD_NUMBER: _ClassVar[int]
    BULLET_EXPIRED_FIELD_NUMBER: _ClassVar[int]
    MARKET_NEWS_FIELD_NUMBER: _ClassVar[int]
    PHASE_CHANGED_FIELD_NUMBER: _ClassVar[int]
    PLAYER_PRESENCE_FIELD_NUMBER: _ClassVar[int]
    bullet_fired: BulletFired
    spawned: Spawned
    hit: Hit
    bullet_expired: BulletExpired
    market_news: MarketNews
    phase_changed: PhaseChanged
    player_presence: PlayerPresence
    def __init__(self, bullet_fired: _Optional[_Union[BulletFired, _Mapping]] = ..., spawned: _Optional[_Union[Spawned, _Mapping]] = ..., hit: _Optional[_Union[Hit, _Mapping]] = ..., bullet_expired: _Optional[_Union[BulletExpired, _Mapping]] = ..., market_news: _Optional[_Union[MarketNews, _Mapping]] = ..., phase_changed: _Optional[_Union[PhaseChanged, _Mapping]] = ..., player_presence: _Optional[_Union[PlayerPresence, _Mapping]] = ...) -> None: ...

class BulletFired(_message.Message):
    __slots__ = ()
    BULLET_ID_FIELD_NUMBER: _ClassVar[int]
    SEAT_FIELD_NUMBER: _ClassVar[int]
    CLIENT_SEQ_FIELD_NUMBER: _ClassVar[int]
    ANGLE_FIELD_NUMBER: _ClassVar[int]
    BET_FIELD_NUMBER: _ClassVar[int]
    FIRE_TICK_FIELD_NUMBER: _ClassVar[int]
    bullet_id: int
    seat: int
    client_seq: int
    angle: int
    bet: int
    fire_tick: int
    def __init__(self, bullet_id: _Optional[int] = ..., seat: _Optional[int] = ..., client_seq: _Optional[int] = ..., angle: _Optional[int] = ..., bet: _Optional[int] = ..., fire_tick: _Optional[int] = ...) -> None: ...

class Spawned(_message.Message):
    __slots__ = ()
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    PATH_ID_FIELD_NUMBER: _ClassVar[int]
    SPAWN_TICK_FIELD_NUMBER: _ClassVar[int]
    target_id: int
    kind: _common_pb2.TargetKind
    path_id: int
    spawn_tick: int
    def __init__(self, target_id: _Optional[int] = ..., kind: _Optional[_Union[_common_pb2.TargetKind, str]] = ..., path_id: _Optional[int] = ..., spawn_tick: _Optional[int] = ...) -> None: ...

class Hit(_message.Message):
    __slots__ = ()
    BULLET_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    KILLED_FIELD_NUMBER: _ClassVar[int]
    PAYOUT_FIELD_NUMBER: _ClassVar[int]
    FAKE_FIELD_NUMBER: _ClassVar[int]
    bullet_id: int
    target_id: int
    x: int
    y: int
    killed: bool
    payout: int
    fake: bool
    def __init__(self, bullet_id: _Optional[int] = ..., target_id: _Optional[int] = ..., x: _Optional[int] = ..., y: _Optional[int] = ..., killed: _Optional[bool] = ..., payout: _Optional[int] = ..., fake: _Optional[bool] = ...) -> None: ...

class BulletExpired(_message.Message):
    __slots__ = ()
    BULLET_ID_FIELD_NUMBER: _ClassVar[int]
    bullet_id: int
    def __init__(self, bullet_id: _Optional[int] = ...) -> None: ...

class MarketNews(_message.Message):
    __slots__ = ()
    NEWS_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    MAGNITUDE_BP_FIELD_NUMBER: _ClassVar[int]
    RAMP_TICKS_FIELD_NUMBER: _ClassVar[int]
    news: _common_pb2.NewsKind
    kind: _common_pb2.TargetKind
    magnitude_bp: int
    ramp_ticks: int
    def __init__(self, news: _Optional[_Union[_common_pb2.NewsKind, str]] = ..., kind: _Optional[_Union[_common_pb2.TargetKind, str]] = ..., magnitude_bp: _Optional[int] = ..., ramp_ticks: _Optional[int] = ...) -> None: ...

class PhaseChanged(_message.Message):
    __slots__ = ()
    PHASE_FIELD_NUMBER: _ClassVar[int]
    phase: _common_pb2.RoomPhase
    def __init__(self, phase: _Optional[_Union[_common_pb2.RoomPhase, str]] = ...) -> None: ...

class PlayerPresence(_message.Message):
    __slots__ = ()
    SEAT_FIELD_NUMBER: _ClassVar[int]
    CONNECTED_FIELD_NUMBER: _ClassVar[int]
    IS_BOT_FIELD_NUMBER: _ClassVar[int]
    seat: int
    connected: bool
    is_bot: bool
    def __init__(self, seat: _Optional[int] = ..., connected: _Optional[bool] = ..., is_bot: _Optional[bool] = ...) -> None: ...

class Snapshot(_message.Message):
    __slots__ = ()
    TICK_FIELD_NUMBER: _ClassVar[int]
    PHASE_FIELD_NUMBER: _ClassVar[int]
    PLAYERS_FIELD_NUMBER: _ClassVar[int]
    TARGETS_FIELD_NUMBER: _ClassVar[int]
    BULLETS_FIELD_NUMBER: _ClassVar[int]
    PRICES_FIELD_NUMBER: _ClassVar[int]
    NEXT_TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    NEXT_BULLET_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_HASH_FIELD_NUMBER: _ClassVar[int]
    tick: int
    phase: _common_pb2.RoomPhase
    players: _containers.RepeatedCompositeFieldContainer[_common_pb2.PlayerState]
    targets: _containers.RepeatedCompositeFieldContainer[_common_pb2.TargetState]
    bullets: _containers.RepeatedCompositeFieldContainer[_common_pb2.BulletState]
    prices: _containers.RepeatedScalarFieldContainer[int]
    next_target_id: int
    next_bullet_id: int
    state_hash: int
    def __init__(self, tick: _Optional[int] = ..., phase: _Optional[_Union[_common_pb2.RoomPhase, str]] = ..., players: _Optional[_Iterable[_Union[_common_pb2.PlayerState, _Mapping]]] = ..., targets: _Optional[_Iterable[_Union[_common_pb2.TargetState, _Mapping]]] = ..., bullets: _Optional[_Iterable[_Union[_common_pb2.BulletState, _Mapping]]] = ..., prices: _Optional[_Iterable[int]] = ..., next_target_id: _Optional[int] = ..., next_bullet_id: _Optional[int] = ..., state_hash: _Optional[int] = ...) -> None: ...

class FireRejected(_message.Message):
    __slots__ = ()
    CLIENT_SEQ_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    client_seq: int
    reason: _common_pb2.RejectReason
    def __init__(self, client_seq: _Optional[int] = ..., reason: _Optional[_Union[_common_pb2.RejectReason, str]] = ...) -> None: ...

class Pong(_message.Message):
    __slots__ = ()
    CLIENT_TIME_MS_FIELD_NUMBER: _ClassVar[int]
    SERVER_TICK_FIELD_NUMBER: _ClassVar[int]
    TICK_ELAPSED_MS_FIELD_NUMBER: _ClassVar[int]
    client_time_ms: int
    server_tick: int
    tick_elapsed_ms: int
    def __init__(self, client_time_ms: _Optional[int] = ..., server_tick: _Optional[int] = ..., tick_elapsed_ms: _Optional[int] = ...) -> None: ...

class RoundResult(_message.Message):
    __slots__ = ()
    MATCH_ID_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    FINAL_PRICES_FIELD_NUMBER: _ClassVar[int]
    FINAL_STATE_HASH_FIELD_NUMBER: _ClassVar[int]
    TOTAL_WAGERED_FIELD_NUMBER: _ClassVar[int]
    TOTAL_PAID_OUT_FIELD_NUMBER: _ClassVar[int]
    match_id: str
    seed: bytes
    results: _containers.RepeatedCompositeFieldContainer[PlayerResult]
    final_prices: _containers.RepeatedScalarFieldContainer[int]
    final_state_hash: int
    total_wagered: int
    total_paid_out: int
    def __init__(self, match_id: _Optional[str] = ..., seed: _Optional[bytes] = ..., results: _Optional[_Iterable[_Union[PlayerResult, _Mapping]]] = ..., final_prices: _Optional[_Iterable[int]] = ..., final_state_hash: _Optional[int] = ..., total_wagered: _Optional[int] = ..., total_paid_out: _Optional[int] = ...) -> None: ...

class PlayerResult(_message.Message):
    __slots__ = ()
    SEAT_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    IS_BOT_FIELD_NUMBER: _ClassVar[int]
    CHIPS_FIELD_NUMBER: _ClassVar[int]
    INVENTORY_UNITS_FIELD_NUMBER: _ClassVar[int]
    INVENTORY_VALUE_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    RANK_FIELD_NUMBER: _ClassVar[int]
    seat: int
    display_name: str
    is_bot: bool
    chips: int
    inventory_units: _containers.RepeatedScalarFieldContainer[int]
    inventory_value: int
    score: int
    rank: int
    def __init__(self, seat: _Optional[int] = ..., display_name: _Optional[str] = ..., is_bot: _Optional[bool] = ..., chips: _Optional[int] = ..., inventory_units: _Optional[_Iterable[int]] = ..., inventory_value: _Optional[int] = ..., score: _Optional[int] = ..., rank: _Optional[int] = ...) -> None: ...
