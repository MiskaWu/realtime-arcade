from memoryrush.v1 import realtime_pb2 as _realtime_pb2
from memoryrush.v1 import replay_pb2 as _replay_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GuestLoginRequest(_message.Message):
    __slots__ = ()
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    display_name: str
    def __init__(self, display_name: _Optional[str] = ...) -> None: ...

class GuestLoginResponse(_message.Message):
    __slots__ = ()
    PLAYER_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    ACCESS_TOKEN_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    player_id: str
    display_name: str
    access_token: str
    expires_at: int
    def __init__(self, player_id: _Optional[str] = ..., display_name: _Optional[str] = ..., access_token: _Optional[str] = ..., expires_at: _Optional[int] = ...) -> None: ...

class JoinMatchRequest(_message.Message):
    __slots__ = ()
    PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    protocol_version: int
    def __init__(self, protocol_version: _Optional[int] = ...) -> None: ...

class JoinMatchResponse(_message.Message):
    __slots__ = ()
    ROOM_ID_FIELD_NUMBER: _ClassVar[int]
    MATCH_ID_FIELD_NUMBER: _ClassVar[int]
    SEAT_FIELD_NUMBER: _ClassVar[int]
    WS_URL_FIELD_NUMBER: _ClassVar[int]
    ROOM_TOKEN_FIELD_NUMBER: _ClassVar[int]
    room_id: str
    match_id: str
    seat: int
    ws_url: str
    room_token: str
    def __init__(self, room_id: _Optional[str] = ..., match_id: _Optional[str] = ..., seat: _Optional[int] = ..., ws_url: _Optional[str] = ..., room_token: _Optional[str] = ...) -> None: ...

class GetDailyLeaderboardRequest(_message.Message):
    __slots__ = ()
    DAY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    day: str
    limit: int
    def __init__(self, day: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class GetDailyLeaderboardResponse(_message.Message):
    __slots__ = ()
    DAY_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    day: str
    entries: _containers.RepeatedCompositeFieldContainer[LeaderboardEntry]
    def __init__(self, day: _Optional[str] = ..., entries: _Optional[_Iterable[_Union[LeaderboardEntry, _Mapping]]] = ...) -> None: ...

class LeaderboardEntry(_message.Message):
    __slots__ = ()
    RANK_FIELD_NUMBER: _ClassVar[int]
    PLAYER_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    BEST_SCORE_FIELD_NUMBER: _ClassVar[int]
    MATCHES_PLAYED_FIELD_NUMBER: _ClassVar[int]
    rank: int
    player_id: str
    display_name: str
    best_score: int
    matches_played: int
    def __init__(self, rank: _Optional[int] = ..., player_id: _Optional[str] = ..., display_name: _Optional[str] = ..., best_score: _Optional[int] = ..., matches_played: _Optional[int] = ...) -> None: ...

class GetReplayRequest(_message.Message):
    __slots__ = ()
    MATCH_ID_FIELD_NUMBER: _ClassVar[int]
    match_id: str
    def __init__(self, match_id: _Optional[str] = ...) -> None: ...

class GetReplayResponse(_message.Message):
    __slots__ = ()
    REPLAY_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    replay: _replay_pb2.ReplayLog
    result: _realtime_pb2.RoundResult
    def __init__(self, replay: _Optional[_Union[_replay_pb2.ReplayLog, _Mapping]] = ..., result: _Optional[_Union[_realtime_pb2.RoundResult, _Mapping]] = ...) -> None: ...
