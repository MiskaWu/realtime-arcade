"""重產 testdata/deal_vectors.json：從 docs/spec/game-rules.md 另寫一份的發牌、補牌與派彩，不看 Go 的實作。

用法（repo 根目錄）：
    uv run --no-project python games/baccarat/shared/gen_deal_vectors.py > games/baccarat/shared/testdata/deal_vectors.json
只用標準函式庫。規格沒變時，重產的結果要和版控裡的逐位元組相同。
"""

import hashlib
import json
import sys

CARDS = 8 * 52
STREAM_DEAL = 1
STAKE = 100
VECTORS = 64


def prf(seed: bytes, stream: int, counter: int) -> int:
    """§5.1。"""
    digest = hashlib.sha256(seed + bytes([stream]) + counter.to_bytes(8, "big")).digest()
    return int.from_bytes(digest[:8], "big")


def deal(seed: bytes) -> list[int]:
    """§5.2，照虛擬碼整副排開。"""
    deck = list(range(CARDS))
    for i in range(6):
        j = i + (prf(seed, STREAM_DEAL, i) * (CARDS - i) >> 64)
        deck[i], deck[j] = deck[j], deck[i]
    return deck[:6]


def point(card: int) -> int:
    """§2。"""
    rank = card % 13 + 1
    return rank if rank <= 9 else 0


def resolve(cards: list[int]) -> dict[str, object]:
    """§3。"""
    v = [point(c) for c in cards]
    player, banker = [v[0], v[2]], [v[1], v[3]]
    p, b = sum(player) % 10, sum(banker) % 10
    rest = v[4:]
    if p < 8 and b < 8:
        if p <= 5:
            x = rest.pop(0)
            player.append(x)
            banker_draws = (
                b <= 2
                or (b == 3 and x != 8)
                or (b == 4 and 2 <= x <= 7)
                or (b == 5 and 4 <= x <= 7)
                or (b == 6 and x in (6, 7))
            )
        else:
            banker_draws = b <= 5
        if banker_draws:
            banker.append(rest.pop(0))
    p, b = sum(player) % 10, sum(banker) % 10
    return {
        "used": len(player) + len(banker),
        "player_drew": len(player) == 3,
        "banker_drew": len(banker) == 3,
        "player_point": p,
        "banker_point": b,
        "outcome": "player" if p > b else "banker" if b > p else "tie",
    }


# §4：押 STAKE = 100 的回報（含本金），順序是閒、莊、和三區。
RETURNS = {"player": [200, 0, 0], "banker": [0, 195, 0], "tie": [100, 100, 900]}


def vector(k: int) -> dict[str, object]:
    seed = hashlib.sha256(f"baccarat-vector-{k}".encode()).digest()
    cards = deal(seed)
    result = resolve(cards)
    return {
        "seed": seed.hex(),
        "commit": hashlib.sha256(seed).hexdigest(),
        "prf": [str(prf(seed, STREAM_DEAL, i)) for i in range(6)],
        "cards": cards,
        **result,
        "returns": RETURNS[str(result["outcome"])],
    }


def main() -> None:
    out = {"rules_version": 1, "stake": STAKE, "vectors": [vector(k) for k in range(VECTORS)]}
    json.dump(out, sys.stdout, indent=1)
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
