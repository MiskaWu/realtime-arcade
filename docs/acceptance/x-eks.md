# X EKS 平行驗證：驗收條件

來源：交接 `docs/handoff/05-session-prompts.md`「X EKS 驗證」第 2–5 項、`docs/handoff/04-lanes.md`「閘門與砍線」的 EKS 四條（12/10 18:00），與協調線 2026-12-09 給 X 線的工作說明
（規格先查證台北區域的 EKS、機型、附加元件；單次驗證不超過 10 美元；帳號資訊一律不寫；門檻前沒開成就標「已備妥、未實跑」）。
Helm 套件本身的條件在同目錄的 `x-helm.md`（PR #94）。整份計畫與結果在 [docs/eks-validation.md](../eks-validation.md)。

| # | 條件 | 檢查方式 |
|---|---|---|
| XE1 | 給 aws-infra 的叢集開關規格：預設關閉、開與關各一個 PR、關閉後不留按小時計費的資源；台北區域的 EKS、Kubernetes 版本、機型、節點映像、附加元件、存取政策各有出處，沒查到的標明 | `docs/eks-validation.md`「給 aws-infra 的叢集開關規格」 |
| XE2 | 費用估算逐項有單價與出處，單次驗證不超過 10 美元、從開到關不超過 4 小時，並寫出最多能開幾小時與忘了關的代價；和交接 12「4 小時內自動終止」的差異寫明理由，放進一頁摘要給擁有者確認 | `docs/eks-validation.md`「一頁操作摘要」「費用估算」 |
| XE3 | CI 的權限：信任條件只認 `eks.yml@refs/heads/main` 與 `main` 的 `sub`；IAM 只有該叢集的 `DescribeCluster`；叢集內只到 `arcade` 一個命名空間，且這個命名空間強制 Pod Security restricted（#112 資安審查） | 規格第 5、6 點；aws-infra PR 的 plan 逐條對照；`eks` workflow 部署前驗標籤、用主機網路的 Pod 試跑要被拒 |
| XE4 | 叢集完全由 IaC 經 CI 建立（EKS 閘門第 1 條） | aws-infra 開啟 PR 的套用紀錄 |
| XE5 | 三款以 Helm 部署到叢集，L6 通過（EKS 閘門第 2 條） | `eks` workflow 的報告 |
| XE6 | 叢集上滾動更新期間首頁沒有連不上；強制刪 Pod 後新 Pod 就緒 | `eks` workflow 的報告 |
| XE7 | 階梯容量與混沌測試跑完，結果檔含機型與 commit（EKS 閘門第 3 條、H1） | E 線的結果檔 |
| XE8 | 實際花費與刪除證明寫進文件，刪除證明的每一項是 0；文件與 PR 不含帳號識別碼、ARN、端點 | `docs/eks-validation.md`「刪除證明」；`scripts/check-pr-evidence.sh` 與金鑰掃描 |
| XE9 | 擁有者讀過一頁操作摘要（EKS 閘門第 4 條） | 擁有者在 PR 或對話裡確認 |
| XE10 | 12/10 18:00 前叢集沒開成時，文件狀態標「已備妥、未實跑」，README 不寫 EKS 的結果 | `docs/eks-validation.md` 開頭的狀態行 |
| XE11 | 每小時檢查叢集：開滿 3 小時開 issue、之後每小時提醒；分得出「已關」（查無叢集）與「設定壞了」（扮演角色失敗，讓執行失敗） | `eks` workflow 的排程與它的測試 |
