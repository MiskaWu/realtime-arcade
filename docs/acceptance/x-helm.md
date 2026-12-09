# X Helm 套件（EKS 平行驗證的第一步）：驗收條件

來源：交接 `docs/handoff/05-session-prompts.md`「X EKS 驗證」第 1 項，與協調線 2026-12-09 給 X 線的工作說明
（三款各一個 Deployment 與 Service；就緒與存活探針；停止寬限大於關機總期限；資源上限比照現在的容器；能在本機驗證就驗證，工具走 IaC 或臨時執行）。
說明在 [deploy/helm/README.md](../../deploy/helm/README.md)，整體計畫在 `docs/eks-validation.md`（第二個 PR）。

| # | 條件 | 檢查方式 |
|---|---|---|
| XH1 | 搶記憶體、百家樂、老虎機各一個 Deployment 與一個 Service；Service 只選到自己那款的 Pod；`games` 只給幾款就只產生那幾款 | `deploy/helm/test.sh` |
| XH2 | 就緒探針看 `/readyz`，存活與啟動探針看 `/healthz`；啟動至少等 60 秒 | `deploy/helm/test.sh` |
| XH3 | 停止寬限大於「停止前等待 + 伺服器的關機總期限」；舊 Pod 在寬限內自己排空結束（日誌有「關機完成」），不是被強制停掉 | `test.sh`（數值）、`deploy/helm/kind.test.sh`（實跑） |
| XH4 | 資源上限、關機期限、停止寬限、`GOMEMLIMIT` 和部署包的單元一致（別款 128 MiB、半顆 CPU；搶記憶體 256 MiB、一顆 CPU）；兩邊漂開 CI 就紅 | `test.sh`，CI 的 image workflow「bundle」job |
| XH5 | 在強制 Pod Security「restricted」的命名空間部署得起來；資源通過 API 伺服器的嚴格欄位比對 | `kind.test.sh` |
| XH6 | 本機叢集上 L6 通過；滾動更新期間首頁沒有連不上；強制刪 Pod 後新 Pod 就緒 | `kind.test.sh` 的報告 |
| XH7 | 擋錯的值：沒給映像或摘要、用 latest、遊戲清單空的或重複、名稱不合格、覆寫打錯欄位、停止寬限不夠、副本數不是 1、摘要格式不對、寫了服務類型、密鑰名稱或鍵不合格 | `test.sh` |
| XH8 | 工具鎖在 repo、不全域安裝；新依賴登記在 `docs/references.md` | `tools/k8s/go.mod`、references §4 |

#94 資安審查的追蹤建議（協調線 2026-12-09 交辦，一個 PR 一次修）：

| # | 條件 | 檢查方式 |
|---|---|---|
| XH9 | Service 一律 ClusterIP、映像一律 `倉庫:標籤@摘要`、`values.yaml` 的每個值都只當一個值（帶換行也不會變成另一份資源或另一個欄位）：部署端用 `--skip-schema-validation` 關掉結構描述也一樣 | `test.sh` 的「繞過結構描述」幾項，走訪 `values.yaml` 的每個值；`kind.test.sh` 用摘要參照部署 |
| XH10 | 每個 Go 工具模組（`tools/go.mod`、`tools/*/go.mod`，自動找、不靠清單）都進弱點掃描與金流 SDK 掃描；`tools/k8s` 的 Helm、kind 與 go 版本和 references 對得上 | `scripts/makefile-layers.test.sh`、`scripts/check-no-payment.test.sh`、`make vuln`、`scripts/check-versions.sh` |
