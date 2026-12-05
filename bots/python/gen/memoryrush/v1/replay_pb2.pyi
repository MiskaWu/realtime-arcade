from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ReplayLog(_message.Message):
    __slots__ = ()
    HEADER_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    CHECKPOINTS_FIELD_NUMBER: _ClassVar[int]
    FINAL_STATE_HASH_FIELD_NUMBER: _ClassVar[int]
    header: ReplayHeader
    inputs: _containers.RepeatedCompositeFieldContainer[TickInputs]
    checkpoints: _containers.RepeatedCompositeFieldContainer[HashCheckpoint]
    final_state_hash: int
    def __init__(self, header: _Optional[_Union[ReplayHeader, _Mapping]] = ..., inputs: _Optional[_Iterable[_Union[TickInputs, _Mapping]]] = ..., checkpoints: _Optional[_Iterable[_Union[HashCheckpoint, _Mapping]]] = ..., final_state_hash: _Optional[int] = ...) -> None: ...

class ReplayHeader(_message.Message):
    __slots__ = ()
    MATCH_ID_FIELD_NUMBER: _ClassVar[int]
    RULES_VERSION_FIELD_NUMBER: _ClassVar[int]
    PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    SIM_BUILD_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    SEED_COMMIT_FIELD_NUMBER: _ClassVar[int]
    ROUND_TICKS_FIELD_NUMBER: _ClassVar[int]
    SEAT_IS_BOT_FIELD_NUMBER: _ClassVar[int]
    match_id: str
    rules_version: int
    protocol_version: int
    sim_build: str
    seed: bytes
    seed_commit: bytes
    round_ticks: int
    seat_is_bot: _containers.RepeatedScalarFieldContainer[bool]
    def __init__(self, match_id: _Optional[str] = ..., rules_version: _Optional[int] = ..., protocol_version: _Optional[int] = ..., sim_build: _Optional[str] = ..., seed: _Optional[bytes] = ..., seed_commit: _Optional[bytes] = ..., round_ticks: _Optional[int] = ..., seat_is_bot: _Optional[_Iterable[bool]] = ...) -> None: ...

class TickInputs(_message.Message):
    __slots__ = ()
    TICK_FIELD_NUMBER: _ClassVar[int]
    FIRES_FIELD_NUMBER: _ClassVar[int]
    tick: int
    fires: _containers.RepeatedCompositeFieldContainer[FireInput]
    def __init__(self, tick: _Optional[int] = ..., fires: _Optional[_Iterable[_Union[FireInput, _Mapping]]] = ...) -> None: ...

class FireInput(_message.Message):
    __slots__ = ()
    SEAT_FIELD_NUMBER: _ClassVar[int]
    CLIENT_SEQ_FIELD_NUMBER: _ClassVar[int]
    ANGLE_FIELD_NUMBER: _ClassVar[int]
    BET_FIELD_NUMBER: _ClassVar[int]
    seat: int
    client_seq: int
    angle: int
    bet: int
    def __init__(self, seat: _Optional[int] = ..., client_seq: _Optional[int] = ..., angle: _Optional[int] = ..., bet: _Optional[int] = ...) -> None: ...

class HashCheckpoint(_message.Message):
    __slots__ = ()
    TICK_FIELD_NUMBER: _ClassVar[int]
    STATE_HASH_FIELD_NUMBER: _ClassVar[int]
    tick: int
    state_hash: int
    def __init__(self, tick: _Optional[int] = ..., state_hash: _Optional[int] = ...) -> None: ...
