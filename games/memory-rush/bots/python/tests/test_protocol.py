import hashlib
import itertools
import random

from memoryrush.v1 import common_pb2, realtime_pb2
from memoryrush_bot import protocol


def server(**kw) -> realtime_pb2.ServerMessage:
    return realtime_pb2.ServerMessage(**kw)


def snapshot(tick: int, phase: int, seat: int, last_seq: int, next_fire: int = 0) -> realtime_pb2.ServerMessage:
    p = common_pb2.PlayerState(seat=seat, last_client_seq=last_seq, next_fire_tick=next_fire)
    return server(snapshot=realtime_pb2.Snapshot(tick=tick, phase=phase, players=[p]))


def frame(tick: int, *events: realtime_pb2.Event) -> realtime_pb2.ServerMessage:
    return server(frame=realtime_pb2.Frame(tick=tick, events=list(events)))


def welcome(seat: int, commit: bytes = b"") -> realtime_pb2.ServerMessage:
    return server(welcome=realtime_pb2.Welcome(seat=seat, seed_commit=commit))


def fire_of(b: bytes) -> realtime_pb2.Fire:
    m = realtime_pb2.ClientMessage()
    m.ParseFromString(b)
    assert m.WhichOneof("payload") == "fire"
    return m.fire


def test_commit_ok():
    seed = bytes(range(32))
    assert protocol.commit_ok(seed, hashlib.sha256(seed).digest())
    assert not protocol.commit_ok(seed, hashlib.sha256(b"x").digest())
    assert not protocol.commit_ok(seed[:31], hashlib.sha256(seed[:31]).digest())


def test_hello_round_trips():
    m = realtime_pb2.ClientMessage()
    m.ParseFromString(protocol.hello("tok"))
    assert m.hello.protocol_version == protocol.PROTOCOL_VERSION
    assert m.hello.room_token == "tok"


def test_no_fire_before_playing():
    b = protocol.Bot(rng=random.Random(1))
    b.on_message(welcome(0))
    b.on_message(snapshot(10, common_pb2.ROOM_PHASE_COUNTDOWN, 0, 0))
    b.on_message(frame(11))
    assert b.maybe_fire() is None


def test_fires_in_range_with_gap_and_increasing_seq():
    for seat in range(4):
        b = protocol.Bot(rng=random.Random(seat), gap=8)
        b.on_message(welcome(seat))
        b.on_message(snapshot(100, common_pb2.ROOM_PHASE_PLAYING, seat, 0))
        ticks, seqs = [], []
        for t in range(101, 200):
            b.on_message(frame(t))
            if (msg := b.maybe_fire()) is not None:
                f = fire_of(msg)
                lo, hi = protocol.ANGLE_RANGE[seat]
                assert lo <= f.angle <= hi
                ticks.append(t)
                seqs.append(f.client_seq)
        assert seqs == list(range(1, len(seqs) + 1))
        assert all(b2 - a >= 8 for a, b2 in itertools.pairwise(ticks))


def test_phase_change_event_enables_firing():
    b = protocol.Bot(rng=random.Random(1))
    b.on_message(welcome(2))
    b.on_message(snapshot(0, common_pb2.ROOM_PHASE_COUNTDOWN, 2, 0))
    ev = realtime_pb2.Event(phase_changed=realtime_pb2.PhaseChanged(phase=common_pb2.ROOM_PHASE_PLAYING))
    b.on_message(frame(60, ev))
    assert b.maybe_fire() is not None


def test_snapshot_never_rewinds_seq():
    # lessons L-003：還在路上的 Fire 讓本地序號領先 Snapshot；被蓋回去會造成 STALE_SEQ。
    b = protocol.Bot(rng=random.Random(1), gap=4)
    b.on_message(welcome(1))
    b.on_message(snapshot(100, common_pb2.ROOM_PHASE_PLAYING, 1, 0))
    for t in range(101, 120):
        b.on_message(frame(t))
        b.maybe_fire()
    before = b.seq
    assert before >= 3
    b.on_message(snapshot(120, common_pb2.ROOM_PHASE_PLAYING, 1, before - 2))
    assert b.seq == before
    b.on_message(snapshot(121, common_pb2.ROOM_PHASE_PLAYING, 1, before + 5))
    assert b.seq == before + 5


def test_rejections_are_counted_by_name():
    b = protocol.Bot(rng=random.Random(1))
    b.on_message(
        server(fire_rejected=realtime_pb2.FireRejected(client_seq=1, reason=common_pb2.REJECT_REASON_NOT_PLAYING))
    )
    assert b.rejected == {"REJECT_REASON_NOT_PLAYING": 1}
