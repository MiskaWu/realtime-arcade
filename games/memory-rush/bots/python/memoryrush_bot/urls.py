"""服務根（protocol.md §4「網址的基準」）：--base 可以帶網址前綴，請求路徑與 ws_url 都是對它解析的參照。"""

from __future__ import annotations

from urllib.parse import urljoin

_WS_SCHEMES = (("https://", "wss://"), ("http://", "ws://"))


def service_url(base: str, ref: str) -> str:
    """把相對參照（v1/…）或絕對網址對服務根解析（RFC 3986 §5）。

    服務根結尾補上 /：否則 https://host/memory-rush 加 v1/ws 會解析成 https://host/v1/ws。
    """
    return urljoin(base if base.endswith("/") else base + "/", ref)


def ws_url(base: str, ref: str) -> str:
    """ws_url（伺服器給相對參照 v1/ws，也可能是絕對網址）對服務根解析，再把 http(s) 換成 ws(s)。"""
    url = service_url(base, ref)
    for http, ws in _WS_SCHEMES:
        if url.startswith(http):
            return ws + url[len(http) :]
    return url
