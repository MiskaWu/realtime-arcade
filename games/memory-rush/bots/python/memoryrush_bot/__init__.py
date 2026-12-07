"""搶記憶體的 Python 無頭 bot：訪客登入 → 配對 → WebSocket 打完一局 → 驗種子承諾。"""

import os
import sys

# 產生碼（make proto 的 Python 輸出）放在 games/memory-rush/bots/python/gen；套件載入時先把它加進匯入路徑，
# 子模組與 python -m 都會先跑這裡，匯入順序就不影響。
_GEN = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "gen")
if _GEN not in sys.path:
    sys.path.insert(0, _GEN)
