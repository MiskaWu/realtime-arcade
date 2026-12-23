# 閃光量測

照 WCAG 2.2 的 2.3.1（三次閃光或低於門檻）數一段逐幀錄影的明暗變化：每個約視野 10 度的區塊裡，任一秒內不超過 6 次變化（三次閃光）。
老虎機的慶祝（game-rules §12.3「閃光」、驗收 c-slots-fx F17、F18、F22）用它量。

不是 PEAT 或 Harding 這類正式工具：它們的演算法沒有公開，這裡照公開的定義實作，數字當護欄用。上線前要正式驗，另外用那些工具跑一次。

## 用法

```bash
tools/flash/run.sh                      # 第三款頂級那一局，桌機、直拿、橫放各錄一次並量
tools/flash/run.sh portrait             # 只錄直拿
FLASH_TITLE=neon-hive FLASH_SEED=<玩家種子> FLASH_TAG=hive tools/flash/run.sh desktop
```

`run.sh` 做三件事，每一步自己檢查結束碼：

1. 建置伺服器（`bin/server`）與測試版前端（`games/slots/web/dist-test`）。
2. 跑 `games/slots/web/e2e/staging/flash-record.spec.ts`：在預備站的設定下打開款式、按旋轉，用 Chrome 的畫面串流存下每一幀
   （`NNNNN-<秒>.jpg`），並記下按旋轉、停輪、慶祝、主題角色進出場的時刻（`marks.json`）。平常的 L4 會略過這支，只有設了
   `FLASH_DIR` 才錄。
3. 每種尺寸跑一次 `flash.py`，印出全程與轉動、慶祝、切入三段的數字。

全部不超標時最後一行是「閃光量測：全部通過」，結束碼 0；有超標是 1。輸出預設在 `bin/flash/<時間>/`。

已經有錄影時直接量：

```bash
uv run --project tools/flash python -I tools/flash/flash.py <幀資料夾> <區塊寬> <區塊高>
```

區塊大小照 game-rules §12.3：桌機 341×256、直拿 137×305、橫放 288×120（px），步長 8 px。

## 三種算法

變化的定義照 WCAG：相對亮度一邊變化至少 0.1、較暗的一邊 < 0.8。逐點用遲滯追蹤，方向相反才算下一次。

| 算法 | 怎麼數 | 抓得到 |
|---|---|---|
| 區塊平均 | 整個區塊取平均亮度，再數變化 | 大面積一起閃 |
| 逐像素 | 每個像素各自數；任一秒內 25% 以上面積都經歷了 k 次，就算 k 次（不管是否同時） | 平均看不出來的交錯閃爍 |
| 併 3 幀 | 同一方向的變化在前後 3 幀內蓋到 25% 以上面積，才是一次；每一幀的變化只用一次 | 介於兩者之間，最接近 WCAG 的「同時」 |

紅色閃光另外數：線性 R/(R+G+B) ≥ 0.8 的像素取 max(0, R−G−B)×320，門檻 20。

## 自我測試

```bash
make test-pytool-flash   # pytest：合成的幀，三種算法各自該抓的與該放的
make lint-pytool-flash   # ruff
```

CI 經 `make lint-py` 與 `make verify-l1` 跑這兩個。
