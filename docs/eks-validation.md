# EKS 平行驗證

**狀態（2026-12-09）：已備妥、未實跑。** Helm 套件寫好並在本機 kind 叢集（Kubernetes 1.37）實跑過；給 aws-infra 的叢集開關規格在本文件，等擁有者轉達與套用。
叢集還沒開，所以「在 EKS 上的數字」「實際花費」「刪除證明」都還是空的。12/10 18:00 前叢集沒開成，這份就停在這個狀態交件。

主要的部署仍是共用主機（`deploy/README.md`）。這條驗證要回答的是：同一份映像、同樣的資源上限與換版規則，搬到託管的 Kubernetes 上也成立。
帳號資訊（帳號編號、ARN、儲存桶、叢集端點）一律不寫進這份文件。驗收條件在 [acceptance/x-eks.md](acceptance/x-eks.md)。

## 一頁操作摘要（給擁有者）

| 步驟 | 誰 | 做什麼 | 多久 |
|---|---|---|---|
| 1. 準備 | 擁有者 | 把 X 線給的轉達文字貼進 aws-infra 的協調對話；它照下方「給 aws-infra 的叢集開關規格」開 PR：程式預設關閉（合併後只多一個不計費的 CI 角色），另備一顆把 `eks_validation_enabled` 改成 `true` 的變更。看過兩份 plan，先合併前者 | 約 10 分鐘 |
| 2. 接線 | 擁有者 | 把 aws-infra 的 output `eks_ci_role_arn` 設成 realtime-arcade 的 repo secret `ARCADE_EKS_ROLE`（角色常駐，設一次就好）；叢集名稱固定 `arcade-eks`，區域沿用 repo 變數 `AWS_REGION` | 2 分鐘 |
| 3. 開 | 擁有者 | 挑一段能連續 4 小時的時間，合併「改成 `true`」的變更，aws-infra 的 CI 套用。`eks` workflow 要先在 `main` 上 | 套用約 15～20 分鐘 |
| 4. 跑 | X 線、E 線 | GitHub Actions 對 `main` 手動執行 `eks` workflow：先驗命名空間強制 restricted，再 Helm 部署三款、L6、滾動更新、強制刪 Pod；E 線接著在同一個叢集跑階梯容量 | 約 2 小時 |
| 5. 關 | 擁有者 | 跑完就請 aws-infra 開關閉的變更（`eks_validation_enabled = false`）並合併；**從開到關不超過 4 小時** | 套用約 10～15 分鐘 |
| 6. 確認刪乾淨 | 擁有者 | 在 aws-infra 的對話跑下方「刪除證明」的唯讀檢查，把數字（不含識別碼）貼回來 | 5 分鐘 |

- 開著每小時約 0.28 美元，從開到關 4 小時約 1.1 美元；單次上限 10 美元等於最多開 35 小時。
- 忘了關的代價：叢集開著一天約 6.7 美元，一個月約 200 美元；每月 80 美元的預算也要涵蓋主機（交接 12「每月 AWS 預算警示」）。所以第 5 步不能省：`eks` workflow 每小時檢查一次，開滿 3 小時就開 issue，之後每小時在同一個 issue 留言，直到關掉。
- **和交接 12 的差異，請擁有者確認**：交接 12 寫「臨時機器最晚 4 小時內自動終止」。這個叢集的開關要經 aws-infra 的 PR 與 CI 套用；若在 AWS 那邊排程自動刪除，開關還是 `true` 時，aws-infra 下一次套用就會把叢集建回來【推論】。所以這裡不是自動終止，而是開、測、關在同一段時間內做完，4 小時內由擁有者關，開滿 3 小時起每小時提醒。
- 叢集裡只有這三款遊戲，不接資料庫、不對外開放（沒有負載平衡器），驗證經 port-forward 進去。CI 的權限只到叢集裡的 `arcade` 命名空間，這個命名空間強制 Pod Security restricted：建不了特權、用主機網路或掛主機目錄的 Pod。
- 卡住時：套用失敗或刪不乾淨，回 aws-infra 的對話處理；realtime-arcade 這邊不執行 `aws` 指令，也不碰 aws-infra。

## 現在做到哪裡

| 項目 | 狀態 | 證據 |
|---|---|---|
| Helm 套件（三款各一個 Deployment 與 Service、探針、停止寬限、資源上限） | 完成（PR #94） | `deploy/helm/`；`deploy/helm/test.sh` 全過，CI 的 image workflow 也跑 |
| Helm 加固（服務寫死 ClusterIP、映像摘要必填、關掉結構描述也守得住） | 加固 PR #111，還沒合併 | 合併前 `main` 上的映像摘要仍是選填 |
| 本機 kind 實跑（Kubernetes 1.37，Pod Security restricted） | 完成 | 下方「本機 kind 的數字」 |
| 給 aws-infra 的叢集開關規格 | 完成，等擁有者轉達 | 下方「給 aws-infra 的叢集開關規格」 |
| `eks` workflow（驗命名空間、部署、L6、滾動更新、強制刪 Pod、每小時提醒） | 下一個 PR，要在開叢集之前合併 | — |
| 叢集上的部署、L6、滾動更新、強制刪 Pod | 未實跑（叢集未開） | — |
| 叢集上的階梯容量（E 線） | 未實跑（叢集未開） | — |
| 實際花費與刪除證明 | 未實跑 | — |

## 給 aws-infra 的叢集開關規格

給 aws-infra 協調對話的第二個 PR（第一個是 handoff 02 的 PR 1）。寫的是「要成立什麼」；做法與 aws-infra 現況衝突時，以那邊的 repo 與 plan 為準，差異列在它的 PR 說明。

### 開關

- 一個變數 `eks_validation_enabled`，預設 `false`。除了常駐的 CI 角色（第 5 點，不計費），下面所有資源都只在它是 `true` 時存在；改回 `false` 就全部刪除，不留任何按小時計費的東西。
- 開與關各是一個 PR，由擁有者合併；aws-infra 合併即由 CI 套用，所以「叢集完全由 IaC 經 CI 建立」（04 的 EKS 閘門第 1 條）由這個流程成立。
- 什麼時候開由擁有者決定（handoff 02：12/9 之後、正式環境已上線）。要趕 12/10 18:00 的閘門，最晚 12/10 中午前套用。

### 區域、版本與機型（查證）

| 事實 | 結論 | 查證 | 出處 |
|---|---|---|---|
| EKS 在台北區域 | 有，端點 `eks.ap-east-2.amazonaws.com` | 有出處 | [EKS endpoints and quotas](https://docs.aws.amazon.com/general/latest/gr/eks.html) |
| 用到的 EKS API 在台北 | `CreateCluster`、`CreateNodegroup`、`CreateAddon`、`CreateAccessEntry`、`AssociateAccessPolicy`、`DescribeCluster` 都是可用；CloudFormation 的 `AWS::EKS::Cluster`、`Nodegroup`、`Addon`、`AccessEntry` 也是 | 有出處 | AWS 區域可用性資料（2026-12-09 查；對照組 App Runner 回「不在台北展開」，證明這個查法會說沒有） |
| Kubernetes 版本 | 用 1.37：EKS 已提供；標準支援到 2027-12-01；1.37 在所有有 EKS 的區域都能建 | 有出處 | [EKS 標準支援的版本](https://docs.aws.amazon.com/eks/latest/userguide/kubernetes-versions-standard.html)（1.37 已在 EKS 提供）、[EKS Kubernetes 版本](https://docs.aws.amazon.com/eks/latest/userguide/kubernetes-versions.html)（版本日程） |
| 版本與價格的關係 | 標準支援每叢集每小時 0.10 美元；延伸支援 0.60 美元。1.34 以前都在延伸支援，選錯版本單次費用變三倍 | 有出處 | [EKS 價格](https://aws.amazon.com/eks/pricing/) |
| c7g.large 在台北 | 有（Compute Optimized 的 C7g） | 有出處 | [EC2 instance types by Region](https://docs.aws.amazon.com/ec2/latest/instancetypes/ec2-instance-regions.html) |
| c7g.large 台北時價 | 每小時 0.0819 美元（隨需） | 有出處（aws-infra PR 1 用 pricing API 查得，查詢日期見那個 PR 的說明；第三方 aws-pricing.com 2026-12-09 查同值） | aws-infra PR 1 說明；<https://aws-pricing.com/c7g.large.html> |
| 節點映像 | 託管節點群組的 `AL2023_ARM_64_STANDARD`；AL2 已在 2025-11-26 結束支援 | 有出處；台北有沒有 1.37 的 arm64 映像沒查（建節點群組時會直接失敗，plan 看不出來） | [AL2023 EKS 映像](https://aws.amazon.com/blogs/containers/amazon-eks-optimized-amazon-linux-2023-amis-now-available/) |
| 預設附加元件 | `vpc-cni`、`coredns`、`kube-proxy`。用 API／IaC 建叢集時預設裝成自管版；官方建議改用 EKS 託管附加元件 | 有出處 | [Networking add-ons](https://docs.aws.amazon.com/eks/latest/userguide/eks-networking-add-ons.html)、[`bootstrapSelfManagedAddons`](https://docs.aws.amazon.com/sdk-for-kotlin/api/latest/eks/aws.sdk.kotlin.services.eks.model/-create-cluster-request/bootstrap-self-managed-addons.html) |
| 限定命名空間的存取 | 存取項目（access entry）可關聯 `AmazonEKSAdminPolicy`，範圍設成單一命名空間；它涵蓋 Deployment、Service、Secret（Helm 的版本紀錄）、Job、建與刪 Pod、`pods/portforward`；命名空間只能讀，不能建也不能改標籤 | 有出處 | [Access policy permissions](https://docs.aws.amazon.com/eks/latest/userguide/access-policy-permissions.html) |
| Pod Security | 等級用命名空間的標籤設（`pod-security.kubernetes.io/enforce` 等）；baseline 就禁止主機網路、主機目錄（hostPath）、主機連接埠，restricted 再要求非 root 等 | 有出處 | [EKS 最佳實務：Pod security](https://docs.aws.amazon.com/eks/latest/best-practices/pod-security.html) |
| Terraform 同一個模組建叢集又建 Kubernetes 資源 | 官方警告不要：kubernetes provider 的連線資訊來自同一模組建的叢集時會有難以診斷的錯誤；最可靠是分兩次套用，第二段用資料來源讀叢集。EKS 用 exec 跑 `aws eks get-token` 取權杖 | 有出處 | [kubernetes provider 文件](https://raw.githubusercontent.com/hashicorp/terraform-provider-kubernetes/main/docs/index.md)「Stacking with managed Kubernetes cluster resources」「Exec plugins」 |
| API 端點 | 新叢集預設只開公開端點；可另開私有端點，開了之後節點到控制平面的流量留在 VPC 內；公開端點可用 CIDR 清單限制來源 | 有出處 | [Cluster API server endpoint](https://docs.aws.amazon.com/eks/latest/userguide/cluster-endpoint.html) |
| 節點放公有子網路 | 子網路必須自動配發公有 IPv4（`MapPublicIpOnLaunch`）；用啟動範本的託管節點群組也可以改設 `AssociatePublicIpAddress` | 有出處 | [VPC and subnet requirements](https://docs.aws.amazon.com/eks/latest/userguide/network-reqs.html) |
| 查不存在的叢集 | `DescribeCluster` 回 `ResourceNotFoundException`（404），和權限不足分得開 | 有出處 | [DescribeCluster](https://docs.aws.amazon.com/eks/latest/APIReference/API_DescribeCluster.html) |
| 節點的 SSH | 給了 SSH 金鑰卻沒指定來源安全群組時，22 埠對 0.0.0.0/0 開放 | 有出處 | [RemoteAccessConfig](https://docs.aws.amazon.com/eks/latest/APIReference/API_RemoteAccessConfig.html) |
| 節點角色 | `AmazonEKSWorkerNodePolicy`、`AmazonEC2ContainerRegistryPullOnly`；VPC CNI 沒有另外的角色時還要 `AmazonEKS_CNI_Policy` | 有出處 | [Worker nodes join](https://repost.aws/knowledge-center/eks-worker-nodes-cluster) |
| Pod 拿不到節點的身分 | IMDSv2 必填、跳數上限 1：沒有用主機網路的 Pod 問不到節點角色的憑證 | 有出處 | [限制 Pod 存取 IMDS](https://docs.aws.amazon.com/whitepapers/latest/security-practices-multi-tenant-saas-applications-eks/restrict-the-use-of-host-networking-and-block-access-to-instance-metadata-service.html) |
| 公有 IPv4 | 每個每小時 0.005 美元 | 有出處 | [Public IPv4 charge](https://aws.amazon.com/blogs/aws/new-aws-public-ipv4-address-charge-public-ip-insights/) |

### 要建的東西（`eks_validation_enabled = true` 時）

1. **叢集** `arcade-eks`，Kubernetes `1.37`，區域 `ap-east-2`。
   - `upgrade_policy` 設 `STANDARD`：不進延伸支援（官方預設是開，到期會改收 0.60 美元）。
   - 認證模式 `API`（只用存取項目，不用 `aws-auth` ConfigMap）。
   - `bootstrap_self_managed_addons = false`：不裝自管版的附加元件，只用第 4 點的託管版。
   - API 端點公開與私有都開：公開給 GitHub 託管執行器連，私有讓節點到控制平面的流量留在 VPC 內。認證一律走 IAM。公開端點不限來源，見下方「已知限制」。
   - 控制平面日誌不開（省 CloudWatch 費用）。
   - 子網路：沿用 aws-infra 現有 VPC 的公有子網路，至少兩個可用區（EKS 的要求）；不夠就補一個子網路。放節點的子網路要自動配發公有 IPv4（`MapPublicIpOnLaunch`），或在啟動範本設 `AssociatePublicIpAddress`。不建 NAT gateway（按小時計費，會讓單次費用翻倍以上【推論】）。
2. **託管節點群組**：`c7g.large`，`AL2023_ARM_64_STANDARD`，隨需（不用 Spot：中途被收回會打斷量測），最小、最大、期望都是 2。
   - 放在同一個可用區的公有子網路：兩台之間的流量不跨區計費，E 線的負載機與伺服器之間延遲一致。
   - 根磁碟 20 GiB gp3（預設值）。
   - 啟動範本：IMDSv2 必填、跳數上限 1；`Project = arcade-eks` 標籤帶到執行個體與磁碟（刪除證明用標籤查）。
   - 不開 SSH：不設 `remote_access`（給了金鑰卻沒指定來源，22 埠會對所有位址開放）。啟動範本不自訂安全群組，用 EKS 建的叢集安全群組；不加任何對 0.0.0.0/0 開放的連入規則。
   - 兩台的理由：E 線的負載產生器排在另一台（用反親和性，不需要讀節點），量到的延遲才不會混進自己的負載；強制刪 Pod 時也看得到重新排程。
3. **節點角色**：上面三個 AWS 管理的政策。拉取政策用 AWS 管理的那份，不要自己縮到只剩 `arcade-next` 倉庫：`vpc-cni`、`coredns`、`kube-proxy` 的映像放在 AWS 自己帳號的 ECR，縮了節點就起不來【推論】。
4. **託管附加元件**：`vpc-cni`、`coredns`、`kube-proxy`，版本用 1.37 的預設版。`vpc-cni` 要在節點群組之前裝好（節點群組 `depends_on` 它），否則節點不會就緒【推論】。
5. **CI 角色** `github-eks-arcade`：**常駐，不跟著開關**（IAM 角色不計費）。排程檢查靠它分辨「叢集已關」與「設定壞了」：扮演失敗是信任條件或 secret 設錯；扮演成功、`DescribeCluster` 回 `ResourceNotFoundException` 才是已關。
   - 信任條件沿用 aws-infra 的 `ci_trust` 結構（PR 1）：`aud = sts.amazonaws.com`、`repository_id` 是 realtime-arcade、`sub` 只有 `…:ref:refs/heads/main`、`job_workflow_ref` 只有 `…/.github/workflows/eks.yml@refs/heads/main`。沒有 tag、`pull_request`、`environment`。
   - IAM 權限只有 `arcade-eks` 這個叢集 ARN 的 `eks:DescribeCluster`（取連線資訊與建立時間；取權杖不需要額外權限）。不給 ECR、S3、SSM、EC2。
   - 存取項目（跟著開關）：類型 `STANDARD`，關聯 `AmazonEKSAdminPolicy`，範圍是命名空間 `arcade`。
6. **命名空間 `arcade`，強制 Pod Security restricted（必要條件）**：
   - 標籤 `pod-security.kubernetes.io/enforce=restricted`，`audit` 與 `warn` 也設 `restricted`。Helm 套件符合 restricted，已在 kind 驗過（`deploy/helm/kind.test.sh`）。
   - 理由（#112 資安審查）：`AmazonEKSAdminPolicy` 在命名空間內能建 Pod。不強制的話，CI 身分能建用主機網路、掛主機目錄或特權的 Pod。用主機網路的 Pod 擋不住 IMDS（跳數上限只擋沒用主機網路的），拿得到節點角色。節點角色帶 `AmazonEKS_CNI_Policy`，網卡動作的範圍是整個帳號，叢集又在 aws-infra 的共用 VPC，等於能改共用主機網卡的安全群組。只把 CNI 權限移到 `vpc-cni` 自己的角色不夠：特權 Pod 可以經主機目錄讀到 `aws-node` 的權杖。
   - 由 aws-infra 用 kubernetes provider 建，provider 用 exec 跑 `aws eks get-token` 取權杖。官方警告不要和叢集放在同一個模組，最可靠是分兩次套用：第一段建叢集，第二段用資料來源讀叢集再建命名空間；關閉時先拆第二段、再拆第一段（上方查證表「Terraform 同一個模組建叢集又建 Kubernetes 資源」）。aws-infra 已有做法時以那邊為準，差異寫在 PR 說明。
   - CI 改不了這些標籤：`AmazonEKSAdminPolicy` 限定範圍時命名空間只能讀。`eks` workflow 每次部署前另外驗一次（下方「realtime-arcade 這邊會做的」）。
7. **可選**：擁有者的管理身分一個存取項目，關聯 `AmazonEKSClusterAdminPolicy`（叢集範圍），CI 失敗時可以進去看。叢集建立者的管理權限（`bootstrap_cluster_creator_admin_permissions`）照 aws-infra 的慣例。
8. **所有資源加標籤** `Project = arcade-eks`。

### 輸出與 realtime-arcade 的對應

| aws-infra output | realtime-arcade |
|---|---|
| `eks_ci_role_arn`（角色常駐，第一個 PR 合併後就有） | repo secret `ARCADE_EKS_ROLE` |
| `eks_cluster_name`（固定 `arcade-eks`） | 寫在 `eks.yml` 裡，不另設變數 |
| `region` | 沿用 repo 變數 `AWS_REGION` |

節點拉的映像是預備環境的 `arcade-next` 倉庫（`image.yml` 在 `main` 推的那份），倉庫位址沿用 repo 變數 `ARCADE_NEXT_REPOSITORY`。Helm 套件的映像摘要在加固 PR #111 合併後必填（`倉庫:標籤@摘要`），而 CI 角色不給 ECR 權限（上面第 5 點）：`eks.yml` 的標籤與摘要從 GitHub 上 `image.yml` 那次推送取得，不向 ECR 查，aws-infra 不必為此加權限。

### realtime-arcade 這邊會做的（下一個 PR，供對照）

- `.github/workflows/eks.yml`：觸發只有 `workflow_dispatch`（只在 `main` 上有效，別的分支的 `sub` 不符合信任條件）與每小時一次的 `schedule`。不加 `workflow_call`、`pull_request_target`、`workflow_run`、`push`。
- 手動執行：
  1. 扮演 `ARCADE_EKS_ROLE`、取得叢集連線。
  2. 先驗命名空間：讀 `arcade` 的標籤是 `enforce=restricted`，再用伺服器端試跑（`--dry-run=server`）一個用主機網路的 Pod，要被拒。任何一項不成立就停，不部署。
  3. 登入密鑰每次執行新產生（隨機 32 位元組），經 stdin 建 Secret；不沿用預備或正式環境的，也不從 GitHub secret 帶，叢集關掉就跟著刪。
  4. `helm upgrade --install --wait` 三款（帶 `image.digest`），經 port-forward 跑 L6、滾動更新與強制刪 Pod（和 `deploy/helm/kind.test.sh` 同一套檢查），輸出報告。
- 每小時排程：扮演角色後查叢集。扮演失敗就讓這次執行失敗（信任條件或 secret 設錯，不當成已關）；`DescribeCluster` 回 `ResourceNotFoundException` 是已關，什麼都不做；叢集在的話依建立時間算開了多久，滿 3 小時開 issue，已有就留言，每小時一次直到關掉。CI 刪不了叢集，也不該刪。
- `deploy/helm/README.md` 的命名空間那句從「建議」改成必要條件，等 #111 合併後跟這個 PR 一起改（這個分支沒有那個檔）。
- 動到 workflow，PR 會加 `security-reviewer`。

### aws-infra PR 的驗收

1. 預設關閉的程式合併後，plan 只新增常駐的 CI 角色與它的權限政策（不計費），0 修改、0 刪除；之後同樣狀態再 plan 是零差異。
2. 改成 `true` 的 plan：新增的只有上面列的資源，沒有修改或刪除既有資源；逐條對照 CI 角色的信任條件；命名空間的三個 Pod Security 標籤都是 `restricted`。
3. 開與關之後，`Project = arcade-eks` 標籤查得到的資源各是多少，數字寫進 PR 說明（不寫識別碼）。

### 已知限制

- 公開端點不限來源：GitHub 託管執行器的位址很多且會變。靠 IAM 認證、信任條件只認 `main` 的 `eks.yml`、CI 只到一個強制 restricted 的命名空間來擋。要限來源得改用自架執行器，不在這次範圍。
- 節點角色仍帶 `AmazonEKS_CNI_Policy`：靠命名空間強制 restricted，讓 CI 建的 Pod 碰不到節點身分。把 CNI 權限移到 `vpc-cni` 自己的角色是可選的加強，不擋這次。
- 叢集不是自動終止：見一頁摘要的「和交接 12 的差異」。

## 費用估算

| 項目 | 單價（美元） | 數量 | 每小時 | 查證 |
|---|---|---|---|---|
| EKS 控制平面（標準支援） | 0.10／叢集小時 | 1 | 0.100 | 有出處 |
| c7g.large 隨需 | 0.0819／小時 | 2 | 0.164 | 有出處 |
| 公有 IPv4 | 0.005／個小時 | 2 | 0.010 | 有出處 |
| 根磁碟 gp3 20 GiB | 台北單價沒查；以美東 0.08／GB-月估 | 2 | 約 0.005 | 經驗法則 |
| 流量（port-forward 與拉映像） | — | — | 可忽略 | 推論 |
| **合計** | | | **約 0.28** | |

- 一次驗證從開到關不超過 4 小時（開約 20 分鐘、跑約 2 小時、關約 15 分鐘）：約 1.1 美元。單次上限 10 美元 ÷ 0.28 ≈ 35 小時。
- 每小時排程每次只扮演角色、查一次叢集，不到 1 分鐘；常駐的 CI 角色不計費。
- 最軟的一條是 c7g 的時價：官方價目頁沒有直接查到台北，靠 aws-infra 的 pricing API 查詢與一個第三方網站對得上。實際花費等跑完隔天用帳單的 EKS 與 EC2 兩列核對，取代這張表。

## 刪除證明（關閉之後填）

關閉 PR 套用後，擁有者在 aws-infra 的對話用唯讀身分在 `ap-east-2` 查下面幾項，只回數字：

| 查什麼 | 期望 |
|---|---|
| aws-infra 關閉 PR 的套用紀錄：刪除的資源數 | 等於開啟時新增的資源數 |
| 名為 `arcade-eks` 的 EKS 叢集 | 0 個 |
| 帶 `Project = arcade-eks` 標籤、狀態不是 terminated 的 EC2 執行個體 | 0 台 |
| 帶同一標籤的 EBS 磁碟 | 0 個 |
| 描述以 `aws-K8S-` 開頭、沒被刪掉的網路介面（VPC CNI 留下的） | 0 個 |
| 日誌群組 `/aws/eks/arcade-eks/*` | 0 個（控制平面日誌沒開，查的是有沒有多出來） |
| 帶 `kubernetes.io/cluster/arcade-eks` 標籤的負載平衡器 | 0 個（Service 都是 ClusterIP；Kubernetes 建的負載平衡器會帶這個標籤【推論】） |
| 帶 `Project = arcade-eks` 標籤的 Elastic IP | 0 個 |
| 帶 `Project = arcade-eks` 標籤、沒排定刪除的客戶自管 KMS 金鑰 | 0 把 |
| CI 角色 `github-eks-arcade` | 還在：常駐、不計費，不算殘留 |
| 隔天帳單的 EKS 一列 | 關閉之後的時段沒有費用 |

（未實跑）

## 本機 kind 的數字

`deploy/helm/kind.test.sh`，podman machine 上的 kind 0.33.0、單節點、Kubernetes v1.37.0；三款都有伺服器，命名空間強制 Pod Security restricted。2026-12-09 16:35（台北），commit c8d76de。

| 項目 | 搶記憶體 | 百家樂 | 老虎機 |
|---|---|---|---|
| 部署到全部就緒（`helm --wait`，三款一起） | 4 秒 | 4 秒 | 4 秒 |
| L6（經 port-forward） | 三款合計 25 項通過 | | |
| 滾動更新：探測次數、連不上 | 52 次、0 | 62 次、0 | 48 次、0 |
| 舊 Pod 自己排空結束（日誌有「關機完成」） | 是 | 是 | 是 |
| 強制刪 Pod：新 Pod 就緒 | 4 秒 | 3 秒 | 4 秒 |
| 強制刪 Pod：探測次數、打不到 | 29 次、9 | 25 次、8 | 30 次、10 |

- 強制刪 Pod 那幾秒打不到是預期：每款只有一個副本。
- 結構檢查：6 個資源都通過 API 伺服器的嚴格欄位比對（`kubectl apply --dry-run=server --validate=strict`）。
- 加停止前等待之前，同一個演練的滾動更新百家樂 1 次、搶記憶體 3 次連不上（見下一節第 1 點）。

## 踩到的問題

1. **滾動更新時有幾次連不上。** Pod 開始終止和叢集的轉送規則拿掉它是同時發生的；沒有局在打的伺服器收到停止訊號後幾毫秒就關掉連接埠，規則還沒更新的那段時間送進來的連線被拒。
   kind 實測沒有等待時兩款各 1、3 次連不上；加了停止前等 5 秒（`preStop` 的內建 sleep，映像沒有 shell 不能寫 `exec sleep`）之後是 0 次。主機上沒有這個問題：edge-caddy 對一般請求設了 `lb_try_duration 5s`，連不上會改送另一個位子。教訓 L-1200。
2. **外部的 Kubernetes 結構描述抓不到。** 原本想用 kubeconform 對 1.37 的結構描述做靜態比對，抓取被權限擋下；改成在 kind 上用 API 伺服器嚴格比對，比靜態描述更接近 EKS 的實際行為。
3. **本機埠被別的工作占用。** 另一個工作在 18080 埠跑伺服器，kind 起不來；`kind.test.sh` 照 repo 慣例吃 `PORT_OFFSET` 錯開。
4. **限定命名空間的權限建不了命名空間。** `AmazonEKSAdminPolicy` 限定範圍時只能讀命名空間。第一版因此改用 `default`、不強制 Pod Security；#112 資安審查指出 CI 身分因此能建特權 Pod、拿到節點身分，改成由 aws-infra 建 `arcade` 並強制 restricted（規格第 6 點）。
