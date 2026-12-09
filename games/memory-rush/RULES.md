# 搶記憶體 規章

位階低於 [/CONSTITUTION.md](../../CONSTITUTION.md)；只能增加或收緊。每一條都要指向存在的測試或腳本，由 `scripts/check-game-conformance.sh` 檢查（CI `l0-static`）。
本檔的數值原本寫在憲法第 2、3、4、5 條（2026-12-08 修憲時搬來，依擁有者 2026-12-07 的授權）。數值的唯一來源仍是規格與 `internal/sim/rules/rules.go`；本檔只指向它們，改數值先改規格。

## 基本資料

- 類型：即時多人（四人同房，伺服器權威的 tick 模擬）
- 規格：[game-rules.md](docs/spec/game-rules.md)、[netcode.md](docs/spec/netcode.md)、[protocol.md](docs/spec/protocol.md)　企劃書：尚無（見待補清單）　設計產物：尚無（見待補清單）
- 使用的 platform 模組：尚無（`platform/` 的模組由 P 線抽出後改用；見 ADR-0001）
- 協定套件：`memoryrush.v1`（`proto/memoryrush/v1/`）

## 憲法條文對應

| 條文 | 本遊戲怎麼滿足 | 測試或腳本 |
|---|---|---|
| 第 1 條 | 惡意用戶端送出非法角度、超速開火、偽造 `client_seq`，全數被拒且籌碼不變；被拒的輸入不留公開痕跡 | `TestMaliciousFiresAreRejectedWithoutSideEffects`、`TestRejectedInputsLeaveNoPublicTrace`、`TestFireValidation` |
| 第 2 條 | `internal/sim` 只允許純計算的標準庫套件（depguard `sim-pure`）；不出現浮點、`go` 敘述、`map` 走訪；同種子同輸入同雜湊以 `-count=20 -race` 執行；穩態 `Step` 零配置 | `.golangci.yml`、`scripts/check-sim-purity.sh`、`TestDeterminism`、`TestStepAllocs` |
| 第 3 條 | 籌碼守恆、餘額非負、每次命中的期望派彩恰為押注的 96%、行情不影響帳本。「每局只結算一次」在重複、亂序、重送下的測試尚缺，列在待補清單 | `TestLedgerConservation`、`TestRTPExhaustive`、`TestRTPConvergence`、`TestMarketIndependence`、`TestBulletsSettleInIDOrder` |
| 第 4 條 | `memoryrush.v1` 只做向後相容變更；產生碼不漂移 | `make proto-check`、`make gen-check` |
| 第 5 條 | 動到 sim 非測試檔要同時動到測試；黃金重播只能經 `make golden-update` 重寫；`rules_version` 與黃金檔表頭不一致時 L2 失敗 | `scripts/check-sim-tests.sh`、`make verify-l2` |
| 第 13 條 | 本遊戲的 `shared` 與協定產生碼不被其他遊戲 import | `.golangci.yml` |

## 數值（唯一來源指向規格）

| 項目 | 值 | 規格章節 | 測試 |
|---|---|---|---|
| 帳本不變量 | 任一 tick 結束時 `Σ chips + escrow + house = 4000`；`chips ≥ 0` | [game-rules §10 定理 1、2](docs/spec/game-rules.md#10-守恆與-rtp-論證) | `TestLedgerConservation` |
| 理論 RTP | 每次命中的條件期望派彩 = 押注 × 96%，與玩家策略無關 | [game-rules §10 定理 3](docs/spec/game-rules.md#10-守恆與-rtp-論證) | `TestRTPExhaustive`、`TestRTPConvergence` |
| 收斂容許誤差 | 4σ，σ 由 §10 的變異數表推導 | [game-rules §10](docs/spec/game-rules.md#10-守恆與-rtp-論證) | `TestRTPConvergence` |
| 三角函數表 | 角度單位 4096，表與 `shared/trig.json` 一致 | [game-rules §3](docs/spec/game-rules.md#3-座標時間與數值表示) | `TestTrigTablesMatchSharedJSON`、`TestTablesHash` |

## 本遊戲額外的不變量

| 規則 | 為什麼 | 測試或腳本 |
|---|---|---|
| 行情不得影響籌碼、命中與擊殺 | 行情是演出，不是帳本；換掉行情函式結果完全不變 | `TestMarketIndependence`、`.golangci.yml` |
| 玩家可以重算整局（驗牌） | 開局承諾種子、局終公開；竄改重播一定被發現 | `TestReplayDetectsTampering`、`TestVectorsPRF` |
| Go、TypeScript、Python 三種實作逐位元一致 | 前端預測與驗牌要和伺服器算出同一個結果 | `TestVectorsHash`、`TestVectorsPath`、`TestVectorsBullet` |

## 弱網路門檻

網路條件由 `tools/netsim` 模擬（延遲與抖動加在往返上，上下行各一半；掉包是每則訊息每個方向的機率，換算成重傳延遲）：基準不加；輕度 80 ms、掉包 0.5%；中等 150 ms、抖動 30 ms、掉包 2%；惡劣 300 ms、抖動 80 ms、掉包 3%。四位玩家各用一種條件同一局打完，量對局中的每個畫面。門檻是 07 驗收條件的起始值。

量測的前提有兩道：對局中的畫面間隔中位數不超過 50 ms；同一台主機、不加延遲的基準玩家全部達標（對照組）。測試主機太忙時，凍結、時鐘、逾時與重連會一起失真，這時以「量測無效」失敗，不判斷遊戲（lessons L-1001）。

已知未達的門檻列在測試的 `KNOWN_MISSES`：照量、照報（測試註記與 `weak-network.json`），但不擋 CI，每一筆在待補清單都有對應；修好後拿掉就恢復強制。

| 條件 | 門檻 | 測試 |
|---|---|---|
| 中等（B9） | 誤判重連 0、去同步 0、輸入不遺失（確認逾時或被丟棄的開火 0）、不顯示「網路不穩」。已知未達：輸入不遺失（三次實跑遺失 1、1、0 個） | `games/memory-rush/web/e2e/weak-network.spec.ts` |
| 中等（C6） | 畫面凍結（畫出來的渲染時間超過 100 ms 沒前進）每分鐘不超過 1 次；時鐘跳變（正式估計建立後，套用的偏移一步變動超過 100 ms）0。已知未達：凍結（本機每分鐘 4.7～9.3 次） | `games/memory-rush/web/e2e/weak-network.spec.ts` |
| 中等（C6） | 可見修正每分鐘不超過 1 次：還沒量，測試鉤子沒有可見修正的計數 | `scripts/conformance-pending.tsv` |
| 惡劣（B10） | 不出現「連線失敗」、去同步 0 | `games/memory-rush/web/e2e/weak-network.spec.ts` |
| 惡劣（B10） | 出現「網路不穩」的降級提示：標成預期失敗，遊戲還沒有提示條 | `games/memory-rush/web/e2e/weak-network.spec.ts` |
| 基準、輕度 | 去同步 0、不出現「連線失敗」 | `games/memory-rush/web/e2e/weak-network.spec.ts` |
| 斷線 5 秒，量 4 次（B11） | 網路恢復到畫面繼續（渲染時間再前進）p95 不超過 2000 ms；不出現「連線失敗」 | `games/memory-rush/web/e2e/weak-network.spec.ts` |

## 斷線時的行為

| 時機 | 伺服器行為 | 玩家回來看到什麼 | 測試 |
|---|---|---|---|
| 對局中斷線後重連 | 保留座位與序號，從快照續傳 | 回到原座位，籌碼與子彈狀態不變 | `TestReconnectResumesSeatAndSequence` |
| 同一玩家開第二條連線 | 新連線取代舊連線 | 只剩一個畫面在操作 | `TestSecondConnectionReplacesFirst`、`TestSamePlayerTwiceKeepsOneSeat` |
| 配對中斷線再加入 | 已入座就回原座位，不另開房 | 同一間房、同一個座位 | `TestRejoinWhileSeatedReturnsSameSeat` |
| 用戶端讀太慢 | 佇列滿就踢掉，讓它以快照重連；其他人不受影響 | 被踢的人重連後回到局中 | `TestSlowConsumerIsKickedWithoutHurtingOthers` |
| 用戶端違反協定 | 只關掉違規的那條連線 | 其他玩家照常進行 | `TestProtocolViolationsCloseOnlyTheOffender` |

## UI 門檻

版面由 `tools/uicheck` 檢查，門檻在 `tools/uicheck/src/limits.ts`：觸控目標 44×44、相鄰間距 8 px、字級 12 px、重疊容許 1 px。視窗尺寸五種：手機橫向 844×390、915×412，平板 1024×768，桌機 1280×720、1920×1080。已知違規逐筆列在測試裡：其他違規照常擋下，已知的那筆修好後測試也會失敗，提醒拿掉。

| 畫面 | 檢查 | 測試 |
|---|---|---|
| 大廳（五種尺寸） | 重疊、被蓋住、超出畫面、觸控目標、間距、字級（B12） | `games/memory-rush/web/e2e/ui-check.spec.ts` |
| 對局中（五種尺寸） | 同上。已知違規：HUD 的「承諾」按鈕約 115×32，低於觸控目標 | `games/memory-rush/web/e2e/ui-check.spec.ts` |
| 結算（桌機） | 同上，已知違規同上 | `games/memory-rush/web/e2e/ui-check.spec.ts` |
| 大廳與對局中 | 「純積分，無儲值、無兌換」聲明看得見、沒被蓋住、字級夠（B13）：標成預期失敗，頁面還沒有聲明 | `games/memory-rush/web/e2e/ui-check.spec.ts` |
| 對局中 | 1P 名牌不被庫存面板蓋住（C7）：還沒查，名牌畫在遊戲畫布裡，版面檢查只看得到網頁元素 | `scripts/conformance-pending.tsv` |

## 數學複核紀錄

尚無獨立的數學複核紀錄檔；Fable 5.2 的複核列在 `scripts/conformance-pending.tsv`。
