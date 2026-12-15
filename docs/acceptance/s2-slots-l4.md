# 老虎機的 L4 骨架（S2）

老虎機第一次有合併前的瀏覽器測試：宣告 e2e 能力，`make verify-l4` 起老虎機的伺服器與測試建置跑 Playwright。
加上 L4 用的固定種子，之後的 e2e（第三款觸發的 [G14](s2-neon-geode.md)）才能把要測的局排在前幾局。

| 編號 | 條件 | 驗證 |
|---|---|---|
| L4-1 | `games/slots/game.mk` 宣告 `e2e`；`make verify-l4` 建置老虎機的伺服器與 `VITE_TEST_HOOK=1` 的前端，跑 `games/slots/web/e2e`；CI 的 L4 失敗時上傳兩款的報告 | `GAME=slots make verify-l4`；`.github/workflows/ci.yml` 的 `l4-e2e` |
| L4-2 | 固定伺服器種子 `MR_TEST_SERVER_SEED`（64 位十六進位）只在 `MR_TEST_MODE=1` 而且公開埠綁本機時收；不是測試模式、綁對外位址或省略主機、格式不對都拒絕啟動；日誌只寫有沒有設，不寫值；部署包的任何檔寫了它就擋 | `TestLoadTestSeed`（L1）；`TestFairnessSeed`（每一期都用固定種子）；`deploy/bundle/check.sh`（`check.test.sh` 的「帶了固定伺服器種子」） |
| L4-3 | 固定玩家種子只在測試建置讀網址的 `test_seed`（32 位小寫十六進位，其他當沒帶）；正式建置不含這段 | `testSeed.test.ts`（L1）；`scripts/check-dist.sh`（L0 `make web-build-check`：正式建置有 `test_seed` 就失敗；`scripts/check-dist.test.sh`） |
| L4-4 | 兩個互不相干的新玩家用同一組固定種子，第一局的承諾、玩家種子、盤面與事實欄完全相同；沒有測試掛勾的建置時這條失敗 | `e2e/fixed-seed.spec.ts`（L4） |
| L4-5 | 純積分聲明在主畫面、說明、紀錄與停止畫面（同一個玩家在另一個分頁打開）都看得到，文字等於 `index.html` 的聲明；`scripts/conformance-pending.tsv` 刪掉老虎機的 `points-only-notice` | `e2e/notice.spec.ts`（L4）；規章第 12 條的測試欄 |
