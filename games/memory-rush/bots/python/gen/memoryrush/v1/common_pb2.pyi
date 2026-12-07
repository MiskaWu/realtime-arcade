from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class TargetKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    TARGET_KIND_UNSPECIFIED: _ClassVar[TargetKind]
    TARGET_KIND_MEMORY_CARD: _ClassVar[TargetKind]
    TARGET_KIND_MEMORY_MODULE: _ClassVar[TargetKind]
    TARGET_KIND_SSD: _ClassVar[TargetKind]
    TARGET_KIND_REFURB: _ClassVar[TargetKind]
    TARGET_KIND_GPU_BOSS: _ClassVar[TargetKind]

class RoomPhase(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ROOM_PHASE_UNSPECIFIED: _ClassVar[RoomPhase]
    ROOM_PHASE_WAITING: _ClassVar[RoomPhase]
    ROOM_PHASE_COUNTDOWN: _ClassVar[RoomPhase]
    ROOM_PHASE_PLAYING: _ClassVar[RoomPhase]
    ROOM_PHASE_BOSS: _ClassVar[RoomPhase]
    ROOM_PHASE_SETTLING: _ClassVar[RoomPhase]
    ROOM_PHASE_CLOSED: _ClassVar[RoomPhase]

class RejectReason(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    REJECT_REASON_UNSPECIFIED: _ClassVar[RejectReason]
    REJECT_REASON_RATE_LIMITED: _ClassVar[RejectReason]
    REJECT_REASON_INSUFFICIENT_CHIPS: _ClassVar[RejectReason]
    REJECT_REASON_INVALID_BET: _ClassVar[RejectReason]
    REJECT_REASON_INVALID_ANGLE: _ClassVar[RejectReason]
    REJECT_REASON_NOT_PLAYING: _ClassVar[RejectReason]
    REJECT_REASON_STALE_SEQ: _ClassVar[RejectReason]

class ErrorCode(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ERROR_CODE_UNSPECIFIED: _ClassVar[ErrorCode]
    ERROR_CODE_UNAUTHENTICATED: _ClassVar[ErrorCode]
    ERROR_CODE_INVALID_ARGUMENT: _ClassVar[ErrorCode]
    ERROR_CODE_UNSUPPORTED_VERSION: _ClassVar[ErrorCode]
    ERROR_CODE_ROOM_NOT_FOUND: _ClassVar[ErrorCode]
    ERROR_CODE_ROOM_FULL: _ClassVar[ErrorCode]
    ERROR_CODE_RATE_LIMITED: _ClassVar[ErrorCode]
    ERROR_CODE_SERVER_BUSY: _ClassVar[ErrorCode]
    ERROR_CODE_SLOW_CONSUMER: _ClassVar[ErrorCode]
    ERROR_CODE_REPLACED: _ClassVar[ErrorCode]
    ERROR_CODE_SHUTTING_DOWN: _ClassVar[ErrorCode]
    ERROR_CODE_NOT_FOUND: _ClassVar[ErrorCode]
    ERROR_CODE_INTERNAL: _ClassVar[ErrorCode]

class NewsKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    NEWS_KIND_UNSPECIFIED: _ClassVar[NewsKind]
    NEWS_KIND_PRODUCTION_CUT: _ClassVar[NewsKind]
    NEWS_KIND_ORDER_CANCEL: _ClassVar[NewsKind]
TARGET_KIND_UNSPECIFIED: TargetKind
TARGET_KIND_MEMORY_CARD: TargetKind
TARGET_KIND_MEMORY_MODULE: TargetKind
TARGET_KIND_SSD: TargetKind
TARGET_KIND_REFURB: TargetKind
TARGET_KIND_GPU_BOSS: TargetKind
ROOM_PHASE_UNSPECIFIED: RoomPhase
ROOM_PHASE_WAITING: RoomPhase
ROOM_PHASE_COUNTDOWN: RoomPhase
ROOM_PHASE_PLAYING: RoomPhase
ROOM_PHASE_BOSS: RoomPhase
ROOM_PHASE_SETTLING: RoomPhase
ROOM_PHASE_CLOSED: RoomPhase
REJECT_REASON_UNSPECIFIED: RejectReason
REJECT_REASON_RATE_LIMITED: RejectReason
REJECT_REASON_INSUFFICIENT_CHIPS: RejectReason
REJECT_REASON_INVALID_BET: RejectReason
REJECT_REASON_INVALID_ANGLE: RejectReason
REJECT_REASON_NOT_PLAYING: RejectReason
REJECT_REASON_STALE_SEQ: RejectReason
ERROR_CODE_UNSPECIFIED: ErrorCode
ERROR_CODE_UNAUTHENTICATED: ErrorCode
ERROR_CODE_INVALID_ARGUMENT: ErrorCode
ERROR_CODE_UNSUPPORTED_VERSION: ErrorCode
ERROR_CODE_ROOM_NOT_FOUND: ErrorCode
ERROR_CODE_ROOM_FULL: ErrorCode
ERROR_CODE_RATE_LIMITED: ErrorCode
ERROR_CODE_SERVER_BUSY: ErrorCode
ERROR_CODE_SLOW_CONSUMER: ErrorCode
ERROR_CODE_REPLACED: ErrorCode
ERROR_CODE_SHUTTING_DOWN: ErrorCode
ERROR_CODE_NOT_FOUND: ErrorCode
ERROR_CODE_INTERNAL: ErrorCode
NEWS_KIND_UNSPECIFIED: NewsKind
NEWS_KIND_PRODUCTION_CUT: NewsKind
NEWS_KIND_ORDER_CANCEL: NewsKind

class Error(_message.Message):
    __slots__ = ()
    CODE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    code: ErrorCode
    message: str
    def __init__(self, code: _Optional[_Union[ErrorCode, str]] = ..., message: _Optional[str] = ...) -> None: ...

class PlayerState(_message.Message):
    __slots__ = ()
    SEAT_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    IS_BOT_FIELD_NUMBER: _ClassVar[int]
    CONNECTED_FIELD_NUMBER: _ClassVar[int]
    CHIPS_FIELD_NUMBER: _ClassVar[int]
    WAGERED_FIELD_NUMBER: _ClassVar[int]
    PAID_OUT_FIELD_NUMBER: _ClassVar[int]
    INVENTORY_UNITS_FIELD_NUMBER: _ClassVar[int]
    LAST_CLIENT_SEQ_FIELD_NUMBER: _ClassVar[int]
    NEXT_FIRE_TICK_FIELD_NUMBER: _ClassVar[int]
    seat: int
    display_name: str
    is_bot: bool
    connected: bool
    chips: int
    wagered: int
    paid_out: int
    inventory_units: _containers.RepeatedScalarFieldContainer[int]
    last_client_seq: int
    next_fire_tick: int
    def __init__(self, seat: _Optional[int] = ..., display_name: _Optional[str] = ..., is_bot: _Optional[bool] = ..., connected: _Optional[bool] = ..., chips: _Optional[int] = ..., wagered: _Optional[int] = ..., paid_out: _Optional[int] = ..., inventory_units: _Optional[_Iterable[int]] = ..., last_client_seq: _Optional[int] = ..., next_fire_tick: _Optional[int] = ...) -> None: ...

class TargetState(_message.Message):
    __slots__ = ()
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    PATH_ID_FIELD_NUMBER: _ClassVar[int]
    SPAWN_TICK_FIELD_NUMBER: _ClassVar[int]
    id: int
    kind: TargetKind
    path_id: int
    spawn_tick: int
    def __init__(self, id: _Optional[int] = ..., kind: _Optional[_Union[TargetKind, str]] = ..., path_id: _Optional[int] = ..., spawn_tick: _Optional[int] = ...) -> None: ...

class BulletState(_message.Message):
    __slots__ = ()
    ID_FIELD_NUMBER: _ClassVar[int]
    SEAT_FIELD_NUMBER: _ClassVar[int]
    BET_FIELD_NUMBER: _ClassVar[int]
    ANGLE_FIELD_NUMBER: _ClassVar[int]
    FIRE_TICK_FIELD_NUMBER: _ClassVar[int]
    CLIENT_SEQ_FIELD_NUMBER: _ClassVar[int]
    id: int
    seat: int
    bet: int
    angle: int
    fire_tick: int
    client_seq: int
    def __init__(self, id: _Optional[int] = ..., seat: _Optional[int] = ..., bet: _Optional[int] = ..., angle: _Optional[int] = ..., fire_tick: _Optional[int] = ..., client_seq: _Optional[int] = ...) -> None: ...
