# 02 給 aws-infra 協調對話的 PR 規格

用法：aws-infra 的變更由擁有者轉達給該 repo 的協調對話，同一時間只開一個 PR。
依據：我讀了 `infra/registry.tf`、`infra/host.tf`、`infra/variables.tf`、`infra/ssm.tf`、`infra/budget.tf`、`infra/terraform.tfvars`、`docs/host-platform.md`。本規格沒有執行過，細節由該對話以 plan 為準。不含任何帳號 ID。

## 背景

`MiskaWu/realtime-arcade`（公開 repo，多款即時 H5 遊戲的作品集）要成為共用主機的租戶，並且從 CI 全自動部署，不需要負責人登入。期間：2026-12-07 起，到面試結束為止。

目前的缺口（已在程式確認）：

- `github-ecr-push-<專案>` 只有 ECR 推送權限。上傳部署包與執行 `TenantDeploy` 沒有給 CI 的角色。`infra/ssm.tf` 的註解已預告「之後給 CI 的部署角色只授權這份文件」。
- 推映像角色的信任條件對每個專案都寫死 `sub` 為 `ref:refs/heads/main` 或 `ref:refs/tags/v*`、`job_workflow_ref` 為 `<push_workflow>@refs/heads/main` 或 `@refs/tags/v*`。這套條件分不開「預備環境只收 `main`」與「正式環境只收經人工核准的上架」，而且容納不了用 GitHub 環境（`environment:`）把關的 job：那種 job 的 `sub` 是 `repo:<owner>/<repo>:environment:<名稱>`，不含 ref（GitHub OIDC 文件 Example subject claims：<https://docs.github.com/en/actions/reference/security/oidc>；`bootstrap/roles.tf` 的註解也寫了這點）。
- 主機是 t4g.small（2 GB），已有七個租戶，放不下兩個 Go 伺服器加 PostgreSQL 與 MongoDB。

## PR 1（今晚）

### 1. 兩筆專案

`infra/terraform.tfvars` 的 `projects` 加：

| key | github_repo | push_workflow | `sub` 結尾（接在 `repo:<owner>/<repo>:` 之後） | `job_workflow_ref` 的 ref |
|---|---|---|---|---|
| `arcade`（正式） | `realtime-arcade` | `.github/workflows/release.yml` | 只有 `environment:prod` | 只有 `refs/heads/main` |
| `arcade-next`（預備） | `realtime-arcade` | `.github/workflows/image.yml` | 只有 `ref:refs/heads/main` | 只有 `refs/heads/main` |

- `github_repository_id` 用 `gh api repos/MiskaWu/realtime-arcade --jq .id` 查。
- 兩筆指向同一個 repo。請確認模組沒有「一個 repo 只能對一筆專案」的假設【推論：我沒看到這種限制】。
- 分成兩筆的理由：部署包、秘密路徑、資料庫容器各自獨立，預備環境的錯誤碰不到正式環境。
- 流程：`main` 每次更新，由 `image.yml` 自動建映像並部署到預備環境（job 不設 `environment:`）。正式環境只由 `release.yml` 部署：`release/manifest.json` 的變更合併進 `main` 後觸發，`deploy-prod` 這個 job 掛 GitHub 環境 `prod`，擁有者核准後才開始；建映像、推送、上傳部署包、`TenantDeploy` 都在這一個 job 裡。部署成功後才用 `GITHUB_TOKEN` 打 `v*` tag；這個 tag 只是紀錄，不觸發任何 workflow（GitHub：`GITHUB_TOKEN` 觸發的事件不建立新的 run，<https://docs.github.com/en/actions/concepts/security/github_token>、<https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/trigger-a-workflow>），也不給任何角色。realtime-arcade 不使用 `next` 分支。
- realtime-arcade 這邊的配合設定：`prod` 環境的必要審核者是擁有者，「Deployment branches and tags」只允許 `main`；不要開「Prevent self-reviews」（禁止自己核准）：代理用擁有者的身分合併 manifest 的 PR，觸發部署的人就是擁有者，開了之後擁有者核准不了自己觸發的部署（GitHub：開啟後發起部署的人不能核准，<https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments>）。
- 不填 `dns`：`arcade.miskawu.com` 與 `arcade-next.miskawu.com` 由 `*.miskawu.com` 萬用字元回答。

### 2. 信任條件可設定

`variables.tf` 的 `projects` 物件加三個選配欄位。`sub` 與 `job_workflow_ref` 要分開設，因為 job 掛了 GitHub 環境時，`sub` 換成 `environment:<名稱>`，`job_workflow_ref` 的 `@` 後面卻仍是觸發的 ref【推論，見下方驗收第 5 項】：

```hcl
# 接在 "repo:<owner>/<repo>:" 與 "repo:<owner>@<owner-id>/<repo>@<repo-id>:" 之後
oidc_sub_suffixes  = optional(list(string), ["ref:refs/heads/main", "ref:refs/tags/v*"])
# 接在 "<owner>/<repo>/<push_workflow>@" 之後
oidc_workflow_refs = optional(list(string), ["refs/heads/main", "refs/tags/v*"])
# 有值時另加一個條件：token.actions.githubusercontent.com:ref 必須等於它；不填就不加
oidc_ref           = optional(string)
```

`registry.tf` 的 `sub` 與 `job_workflow_ref` 兩個條件改用前兩個欄位，取代寫死的值；`oidc_ref` 有值時多加一個 `StringEquals` 條件；`aud` 與 `repository_id` 兩個條件不變。設定值：

- `arcade`：`push_workflow = ".github/workflows/release.yml"`、`oidc_sub_suffixes = ["environment:prod"]`、`oidc_workflow_refs = ["refs/heads/main"]`、`oidc_ref = "refs/heads/main"`。
- `arcade-next`：`push_workflow = ".github/workflows/image.yml"`、`oidc_sub_suffixes = ["ref:refs/heads/main"]`、`oidc_workflow_refs = ["refs/heads/main"]`；`oidc_ref` 不填（`sub` 已經帶 ref）。

既有專案不填，行為不變；plan 應顯示既有角色的信任政策無差異。

為什麼 `arcade` 要多一個 `ref` 條件：`sub` 的 `environment:prod` 不含 ref，從 PR 或其他分支掛 `environment: prod` 的 job 也會產生同一個 `sub`。一般 workflow 的 job 靠 `job_workflow_ref` 的 `@refs/heads/main` 分得出來，但它擋不住所有情況：如果 `release.yml` 之後加了 `workflow_call`，任何分支的 workflow 都能寫 `uses: <owner>/realtime-arcade/.github/workflows/release.yml@main` 呼叫它，這時 `job_workflow_ref` 就是 `release.yml@refs/heads/main`（被呼叫的那一份），IAM 分不出呼叫端在哪個分支【推論：依 GitHub 對可重用 workflow 的 `job_workflow_ref` 說明，<https://docs.github.com/en/actions/how-tos/secure-your-work/security-harden-deployments/oidc-with-reusable-workflows>】。剩下擋住的只有 GitHub 網頁上的 `prod` 環境設定，不在 IaC 裡。所以：

- `arcade` 加 `ref = refs/heads/main`。AWS 的 GitHub OIDC 條件鍵有 `token.actions.githubusercontent.com:ref`（沒有 `workflow_ref`；有 `job_workflow_ref`、`environment`）（<https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_iam-condition-keys.html>，Available keys for AWS OIDC federation 的 GitHub 分頁）；GitHub 的 `ref` claim 是「觸發這個 run 的 git ref」（<https://docs.github.com/en/actions/reference/security/oidc>），從別的分支呼叫時是呼叫端的分支，對不上。
- `ref` 條件擋不住在 `main` 情境執行的觸發（`pull_request_target`、`workflow_run` 這類的 `ref` 也是 `main`【推論】），所以 workflow 那邊仍要禁止這些觸發，見下方「realtime-arcade 這邊要配合的 workflow 改動」。

備註：用 `environment` claim 本身當條件也可以（同一份 AWS 文件有列，並註明條件裡放了 `environment` 時 workflow 必須設定環境）；但它和 `sub` 的 `environment:prod` 資訊重複，沿用模組現有的 `sub` 寫法改動最小。

### 3. 專案部署角色

每個專案選配建立 `github-deploy-<專案>`（建議加欄位 `ci_deploy = optional(bool, false)`，只有 `arcade`、`arcade-next` 開）：

- 信任條件：與該專案的推映像角色相同（同 `aud`、同 `repository_id`、同 `push_workflow`、同 `oidc_sub_suffixes`、同 `oidc_workflow_refs`、同 `oidc_ref`）。也就是 `arcade` 的部署角色只有 `release.yml` 在 `main` 上、經 `prod` 環境核准的 job 拿得到；`arcade-next` 的只有 `image.yml` 在 `main` 上、不掛環境的 job 拿得到。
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
- 角色 `github-gameday-arcade`：信任 `realtime-arcade` 的 `.github/workflows/gameday.yml`（只有 `main`；該 job 不設 `environment:`，否則 `sub` 不含 ref）；只能對這兩個群組 `SetDesiredCapacity`、`DescribeAutoScalingGroups`，對帶有群組標籤的機器 `ssm:SendCommand`（文件限一份新的 `GamedayRun`，或 `AWS-RunShellScript` 限標籤），讀寫 `arcade/gameday/*`。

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
5. 信任政策逐條對照（以 plan 輸出的 JSON 為準）：
   - `arcade-next` 兩個角色：`sub` 只有 `…:ref:refs/heads/main`（新舊兩種格式），`job_workflow_ref` 只有 `…/.github/workflows/image.yml@refs/heads/main`。
   - `arcade` 兩個角色：`sub` 只有 `…:environment:prod`（新舊兩種格式），`job_workflow_ref` 只有 `…/.github/workflows/release.yml@refs/heads/main`，`ref` 只有 `refs/heads/main`。
   - 兩者都沒有 `refs/tags/v*`、`pull_request`。

   套用後的實際驗證由 realtime-arcade 做：`image.yml` 在 `main` 上第一次執行能扮演 `arcade-next` 的兩個角色；`release.yml` 第一次上架、`prod` 核准後能扮演 `arcade` 的兩個角色。這兩次 run 的 log 印出解碼後的 `sub`、`job_workflow_ref` 與 `ref`（只印這三個 claim），確認和政策一致；不一致時回報本 PR 修正。PR 上的 job 兩者都扮演不了，理由是信任政策不接受 PR 的 claim：PR 的 `sub` 是 `…:pull_request`、`job_workflow_ref` 的 `@` 後面是 `refs/pull/<N>/merge`【推論】，都對不上。不能拿「PR 的 job 沒申請 `id-token`」當理由：同 repo 分支的 PR 可以在自己的 workflow 檔寫 `id-token: write`。

   審查 workflow（`review.yml`，`pull_request_target` 觸發，給 claude-code-action 申請 `id-token`）也要在第一次上架前對照一次（#124 資安快審的疑問）：它在 `main` 的情境執行，`sub` 是 `…:pull_request` 還是 `…:ref:refs/heads/main` 官方文件沒寫清楚【推論：兩者都有可能】。後者的話 `arcade-next` 的 `sub` 條件攔不住它，只剩 `job_workflow_ref`（`review.yml` 對不上 `image.yml`）擋著。做法：在審查 workflow 的 job 印一次三個 claim（`deploy/ci/oidc-claims.sh`；改 `.github/` 要擁有者合併，印完就拿掉），確認 `job_workflow_ref` 是 `…/review.yml@refs/heads/main`，和兩組角色的政策都對不上。觸發與身分的靜態檢查已擋審查 workflow 換身分、呼叫可重用 workflow、用本地 action（`scripts/check-workflow-triggers.sh`），這一項驗的是雲端那半。

   這一項是本規格最軟的地方：一般（非可重用）workflow 的 `job_workflow_ref` 值，以及掛了環境時 `@` 後面仍是觸發的 ref，GitHub 官方文件沒有寫（只描述可重用 workflow：<https://docs.github.com/en/actions/how-tos/secure-your-work/security-harden-deployments/oidc-with-reusable-workflows>）【推論：依據是 aws-infra 現行角色都拿非可重用 workflow 比對這個 claim】。不成立時 `arcade` 的角色會在第一次上架扮演失敗，不會開出過寬的權限，代價是正式部署卡住。

   `ref` 條件同樣軟：AWS 的條件鍵清單有 `token.actions.githubusercontent.com:ref`（references §4 有登記），但 #41 的資安審查沒能核對第二個來源。失敗模式：第一次上架印出的 `sub`、`job_workflow_ref`、`ref` 三個 claim 都和政策一致，扮演卻被拒，先懷疑 AWS 沒有評估 `ref` 這個鍵（請求裡沒有這個值，`StringEquals` 就不成立）。結果一樣是扮演失敗，權限不會放寬。退路：把 `arcade` 的 `oidc_ref` 拿掉，回到 `job_workflow_ref`、`prod` 環境設定加上觸發禁止清單（見下方「realtime-arcade 這邊要配合的 workflow 改動」）的組合，並把剩下的風險寫下來：`release.yml` 一旦加了 `workflow_call`，IAM 就分不出呼叫端的分支，只剩 GitHub 網頁上的 `prod` 環境設定擋著。
6. 演練群組 `desired` 設為 1 後機器起得來、能被 SSM 指揮；設回 0 後機器終止。
7. 本機演練（`tests/host-sim/run.sh`）對一個範例部署包仍通過。

## 風險

- 這是今晚唯一的關鍵路徑；合不進去時的退路是手動部署（由擁有者執行）。
- 一次設定錯誤會影響七個租戶。realtime-arcade 的每個容器都會設記憶體與 CPU 上限。
- 公開 repo 取得部署權限：信任條件綁 `repository_id`、單一 workflow 檔與 `main`；正式環境另外綁 GitHub 環境 `prod`（擁有者核准、只允許 `main` 部署）。workflow 檔的修改要經 PR 與必要檢查。

## realtime-arcade 這邊會遵守的平台約定（供對照）

- 部署包檔名一律以專案名稱開頭；不寫 `PublishPort=`；對外服務掛 `edge.network` 並設 `NetworkAlias`。
- 對外服務用範本單元（a/b 位子），有 `HealthCmd` 與 `Notify=healthy`；收到 SIGTERM 先讓 `/readyz` 失敗再排空。停止等待時間會設得比伺服器的關機總期限（預設 120 秒）長。
- 來源 IP 只在對端是 edge-caddy 的位址時讀 `X-Real-IP`。
- 映像含 `linux/arm64`；標籤不可覆寫。
- 資料庫只在專案自己的內部網路；`backup.sh` 輸出備份。

## realtime-arcade 這邊要配合的 workflow 改動（供對照）

`release.yml`、`image.yml` 要配合的改動由 B 線在部署 PR 處理，不在 aws-infra，也不在本規格的這次修改裡。要點：

`release.yml`

- `deploy-prod` 補部署步驟：`runs-on` 改成 `ubuntu-24.04-arm`，在 arm64 上原生建映像（共用主機是 arm64，也免掉 QEMU）；扮演 `arcade` 的推映像角色推到 `arcade` 的 ECR，映像標籤用 `vX.Y.Z` 與 commit SHA（倉庫不可覆寫）；扮演 `arcade` 的部署角色上傳部署包、`TenantDeploy`、等結果、跑 L6。角色 ARN 放 repo 變數，不寫進檔案。
- 所有需要 `arcade` 角色的步驟都留在 `deploy-prod` 這一個 job：拆成第二個掛 `prod` 的 job 會再等一次核准；拆成可重用 workflow 會讓 `job_workflow_ref` 變成被呼叫的檔，信任條件就不符合。
- 第一次上架的 run 印出解碼後的 `sub`、`job_workflow_ref` 與 `ref`（見驗收第 5 項）。
- 觸發只能有 `push`：不得加 `workflow_call`、`workflow_dispatch`、`pull_request_target`、`workflow_run`。前一個會讓別的分支以 `release.yml@main` 的身分拿到 `job_workflow_ref`，後幾個會在 `main` 的情境下由別的事件觸發（見第 2 節）。
- 檔頭註解補一行：`arcade` 角色的信任條件綁 `release.yml@refs/heads/main` 與 `environment:prod`（本文件）；改檔名、拆檔或改環境名稱都要先改 aws-infra。
- `tag` job 不用改：部署成功後用 `GITHUB_TOKEN` 打 `v*` tag，不觸發任何 workflow。

`image.yml`

- 觸發加上 `push: branches: [main]`；不加 `tags:`。不得加 `workflow_call`、`pull_request_target`、`workflow_run`。
- 上面兩個檔的觸發限制由 `scripts/check-workflow-triggers.sh` 擋（#114 P-19）：任何 workflow 不得用 `pull_request_target`、`workflow_run`（審查 workflow 例外），能拿 OIDC 權杖的 workflow 只收 `push`、`pull_request`，用到正式環境身分的 job 要掛 `environment: prod`。`make lint-ci` 跑它；審查 workflow 經 `check-review-check.sh` 以基準分支的版本掃 PR。
- 新增推映像與 `deploy-next` 的 job，只在 `github.event_name == 'push' && github.ref == 'refs/heads/main'` 時跑，`permissions` 才給 `id-token: write`；這些 job 不設 `environment:`（設了 `sub` 就不含 ref，扮演不了 `arcade-next`）。第一次在 `main` 上的 run 印出解碼後的 `sub` 與 `job_workflow_ref`。
- `concurrency` 的 `cancel-in-progress: true` 會讓 `main` 上新的推送取消進行中的部署；改成只在 PR 時取消，例如 `cancel-in-progress: ${{ github.event_name == 'pull_request' }}`。
- 檔頭註解拿掉「正式環境（v* tag）」，改成「預備環境（`main`）在這個檔；正式環境由 `release.yml` 在 `prod` 環境核准後部署」；「部署 job 也要在這個檔裡，不能拆成可重用 workflow」保留。

## PR 2：EKS 驗證叢集（另外協調）

完整規格在 [docs/eks-validation.md](../eks-validation.md)「給 aws-infra 的叢集開關規格」（X 線，2026-12-09，含台北區域的查證與費用）。要點：

- 預設關閉的開關 `eks_validation_enabled`；開與關各是一個經協調的 PR，開、測、關在同一段時間內做完，從開到關不超過 4 小時。
- CI 用專屬角色（常駐、不計費），信任條件綁 `eks.yml@refs/heads/main`；不沿用部署角色，因為部署角色綁的是 `image.yml`、`release.yml`。叢集內只到 `arcade` 一個命名空間，這個命名空間強制 Pod Security restricted。
- 只在 12/9 之後、正式環境已上線時才開（開的時機由擁有者決定）。
