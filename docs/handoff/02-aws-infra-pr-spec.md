# 02 給 aws-infra 協調對話的 PR 規格

用法：aws-infra 的變更由擁有者轉達給該 repo 的協調對話，同一時間只開一個 PR。
依據：我讀了 `infra/registry.tf`、`infra/host.tf`、`infra/variables.tf`、`infra/ssm.tf`、`infra/budget.tf`、`infra/terraform.tfvars`、`docs/host-platform.md`。本規格沒有執行過，細節由該對話以 plan 為準。不含任何帳號 ID。

## 背景

`MiskaWu/realtime-arcade`（公開 repo，多款即時 H5 遊戲的作品集）要成為共用主機的租戶，並且從 CI 全自動部署，不需要負責人登入。期間：2026-12-07 起，到面試結束為止。

目前的缺口（已在程式確認）：

- `github-ecr-push-<專案>` 只有 ECR 推送權限。上傳部署包與執行 `TenantDeploy` 沒有給 CI 的角色。`infra/ssm.tf` 的註解已預告「之後給 CI 的部署角色只授權這份文件」。
- 推映像角色的信任條件對每個專案都是 `refs/heads/main` 加 `refs/tags/v*`，無法把「預備環境只收 main、正式環境只收 tag」分開。
- 主機是 t4g.small（2 GB），已有七個租戶，放不下兩個 Go 伺服器加 PostgreSQL 與 MongoDB。

## PR 1（今晚）

### 1. 兩筆專案

`infra/terraform.tfvars` 的 `projects` 加：

| key | github_repo | push_workflow | 允許的 ref |
|---|---|---|---|
| `arcade`（正式） | `realtime-arcade` | `.github/workflows/image.yml` | 只有 `refs/tags/v*` |
| `arcade-next`（預備） | `realtime-arcade` | `.github/workflows/image.yml` | 只有 `refs/heads/main` |

- `github_repository_id` 用 `gh api repos/MiskaWu/realtime-arcade --jq .id` 查。
- 兩筆指向同一個 repo。請確認模組沒有「一個 repo 只能對一筆專案」的假設【推論：我沒看到這種限制】。
- 分成兩筆的理由：部署包、秘密路徑、資料庫容器各自獨立，預備環境的錯誤碰不到正式環境。
- 流程：`main` 每次更新自動部署到預備環境；正式環境只在上架 workflow 打出 `v*` tag 時部署。realtime-arcade 不使用 `next` 分支。
- 不填 `dns`：`arcade.miskawu.com` 與 `arcade-next.miskawu.com` 由 `*.miskawu.com` 萬用字元回答。

### 2. 信任條件可設定

`variables.tf` 的 `projects` 物件加一個選配欄位，例如：

```hcl
push_refs = optional(list(string), ["refs/heads/main", "refs/tags/v*"])
```

`registry.tf` 的 `sub` 與 `job_workflow_ref` 兩個條件改用它，取代寫死的兩個值。`arcade` 設為 `["refs/tags/v*"]`，`arcade-next` 設為 `["refs/heads/main"]`。既有專案不填，行為不變；plan 應顯示既有角色的信任政策無差異。

### 3. 專案部署角色

每個專案選配建立 `github-deploy-<專案>`（建議加欄位 `ci_deploy = optional(bool, false)`，只有 `arcade`、`arcade-next` 開）：

- 信任條件：與該專案的推映像角色相同（同 repo、同 `repository_id`、同 workflow、同 `push_refs`）。
- 權限：
  - `s3:PutObject` 只到部署包儲存桶的 `<專案>/bundle.tar.gz`。
  - `ssm:SendCommand` 只到文件 `TenantDeploy` 與主機這一台。
  - `ssm:GetCommandInvocation`、`ssm:ListCommandInvocations`（讀結果）。
- 輸出：`deploy_role_arns`。

已知限制，請評估可否接受：IAM 無法限制 `SendCommand` 的參數值，所以這個角色技術上可以對別的專案執行 `TenantDeploy`【推論】。影響有限：它寫不到別人的部署包，而同一版重新部署不會重啟任何服務（`docs/host-platform.md`「只重啟需要的」）。若不接受，替代做法是每個專案一份只接受固定專案名稱的 SSM 文件。

### 4. 演練用的臨時機器

用途：容量壓測的伺服器與負載機，跑完即刪，不影響共用主機上的租戶。

建議用 Auto Scaling 群組把數量與機型定死在 IaC 裡，而不是讓角色直接呼叫 `RunInstances`：

- 兩個群組，平常 `desired = 0`：
  - `arcade-gameday-server`：`max_size = 1`。
  - `arcade-gameday-load`：`max_size = 2`。
- 機型：arm64、非突發型的小型運算機種。請沿用 `host.tf` 的 `aws_ec2_instance_type_offerings` 檢查，確認台北區域有貨；沒有就換機型。
- 啟動範本：Ubuntu arm64、podman；執行個體角色只能拉 `arcade` 的 ECR 映像、讀部署包儲存桶的 `arcade/gameday/*`、把結果寫到同一前綴下的 `results/`、接受 SSM。
- 網路：放在既有 VPC 的子網；安全群組只允許兩個群組之間互通，不對外開放連入。
- 保險：開機後固定時間（最晚 4 小時，建議更短）自行把所屬群組的 `desired` 設回 0【推論：做法由該對話決定，重點是不依賴 CI 記得關】。
- 角色 `github-gameday-arcade`：信任 `realtime-arcade` 的 `.github/workflows/gameday.yml`（只有 `main`）；只能對這兩個群組 `SetDesiredCapacity`、`DescribeAutoScalingGroups`，對帶有群組標籤的機器 `ssm:SendCommand`（文件限一份新的 `GamedayRun`，或 `AWS-RunShellScript` 限標籤），讀寫 `arcade/gameday/*`。

### 5. 主機升級與預算

- `host_instance_type = "t4g.large"`（8 GB）。負責人已核准。
- `budget_monthly_usd` 由 30 調高到 80（含主機升級與演練；單次演練上限 10 美元）。
- 兩處都加註解：「2026-12-07 為 realtime-arcade 暫時調整；展示期結束後改回 t4g.small 與原上限」，並在 `docs/host-platform.md` 的日常操作記一筆。

注意：改機型會讓主機停機重開，七個既有租戶中斷一到三分鐘【推論】。請在離峰套用，套用後逐一確認各租戶的健康檢查。Elastic IP 與資料碟不變。

## 驗收

1. plan 中既有專案的角色、信任政策、主機角色政策沒有非預期差異。
2. 套用後：兩個 ECR 倉庫、四個角色（兩個推映像、兩個部署）、一個演練角色、兩個群組都存在；輸出有對應的 ARN。
3. 主機角色能讀 `/arcade/*`、`/arcade-next/*` 與兩個部署包前綴。
4. 主機重開後，既有七個租戶的網址都回 200。
5. 從 realtime-arcade 的 `main` 能扮演 `arcade-next` 的兩個角色，不能扮演 `arcade` 的；從 `v*` tag 能扮演 `arcade` 的兩個角色；其他分支兩者都不能。
6. 演練群組 `desired` 設為 1 後機器起得來、能被 SSM 指揮；設回 0 後機器終止。
7. 本機演練（`tests/host-sim/run.sh`）對一個範例部署包仍通過。

## 風險

- 這是今晚唯一的關鍵路徑；合不進去時的退路是手動部署（由擁有者執行）。
- 一次設定錯誤會影響七個租戶。realtime-arcade 的每個容器都會設記憶體與 CPU 上限。
- 公開 repo 取得部署權限：信任條件綁 `repository_id` 與單一 workflow 檔；workflow 檔的修改要經 PR 與必要檢查。

## realtime-arcade 這邊會遵守的平台約定（供對照）

- 部署包檔名一律以專案名稱開頭；不寫 `PublishPort=`；對外服務掛 `edge.network` 並設 `NetworkAlias`。
- 對外服務用範本單元（a/b 位子），有 `HealthCmd` 與 `Notify=healthy`；收到 SIGTERM 先讓 `/readyz` 失敗再排空。停止等待時間會設得比伺服器的關機總期限（預設 120 秒）長。
- 來源 IP 只在對端是 edge-caddy 的位址時讀 `X-Real-IP`。
- 映像含 `linux/arm64`；標籤不可覆寫。
- 資料庫只在專案自己的內部網路；`backup.sh` 輸出備份。

## PR 2（之後，另外協調；不在今晚）

EKS 驗證叢集，做成預設關閉的開關（例如 `eks_validation_enabled = false`）：

- 開：建叢集、一個小型節點群組、給 `realtime-arcade` 的部署角色一個限定命名空間的存取項目。
- 關：全部刪除。
- 只在 12/9 之後、正式環境已上線時才開；用完即關。開與關各是一個經協調的 PR。
- 先確認台北區域的 EKS、所需機型與附加元件是否可用【推論】。
