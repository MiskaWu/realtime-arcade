"""服務根（protocol.md §4「網址的基準」）：--base 可以帶網址前綴，請求與 ws_url 都對它解析。"""

import pytest

from memoryrush_bot.urls import service_url, ws_url


@pytest.mark.parametrize(
    ("base", "ref", "want"),
    [
        ("http://127.0.0.1:8080", "v1/auth/guest", "http://127.0.0.1:8080/v1/auth/guest"),
        ("https://host/memory-rush", "v1/match/join", "https://host/memory-rush/v1/match/join"),
        ("https://host/memory-rush/", "v1/match/join", "https://host/memory-rush/v1/match/join"),
    ],
)
def test_service_url(base: str, ref: str, want: str) -> None:
    assert service_url(base, ref) == want


@pytest.mark.parametrize(
    ("base", "ref", "want"),
    [
        ("http://127.0.0.1:8080", "v1/ws", "ws://127.0.0.1:8080/v1/ws"),
        ("https://host/memory-rush", "v1/ws", "wss://host/memory-rush/v1/ws"),
        ("https://host/memory-rush/", "v1/ws", "wss://host/memory-rush/v1/ws"),
        # 舊伺服器的值在根目錄照舊
        ("http://127.0.0.1:8080", "/v1/ws", "ws://127.0.0.1:8080/v1/ws"),
        # 絕對網址照用，只換協定
        ("https://host/memory-rush", "wss://other.example/v1/ws", "wss://other.example/v1/ws"),
        ("https://host/memory-rush", "http://other.example:1/v1/ws", "ws://other.example:1/v1/ws"),
    ],
)
def test_ws_url(base: str, ref: str, want: str) -> None:
    assert ws_url(base, ref) == want
