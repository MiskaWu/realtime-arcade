# Helm 套件（EKS 平行驗證，X 線）

主要的部署仍是共用主機上的部署包（`deploy/bundle`，見 `deploy/README.md`）。這裡的套件是 EKS 平行驗證用的第二條路：
同一份映像、同一組 `MR_*` 變數、同樣的資源上限與關機期限，換成 Kubernetes 的 Deployment 與 Service。
驗證的計畫、aws-infra 的叢集開關規格與結果在 [docs/eks-validation.md](../../docs/eks-validation.md)。

## 內容

`arcade/` 對 `games` 裡的每一款產生一個 Deployment 與一個 Service，名稱是 `<release>-<遊戲>`。

| 項目 | 做法 | 依據 |
|---|---|---|
| 容器 | `/app/<遊戲>/server`；`MR_ADDR=0.0.0.0:8080`、`MR_ADMIN_ADDR=127.0.0.1:9090`、`MR_WEB_DIR=/app/<遊戲>/web`、`MR_SHUTDOWN_TIMEOUT_MS`、`GOMEMLIMIT` | 部署包的單元（`deploy/README.md`「新遊戲的伺服器要配合什麼」） |
| 映像 | 一律寫成 `倉庫:標籤@摘要`：倉庫、標籤、摘要都必填，標籤不收 `latest` | 部署包同樣的寫法；標籤可以被改指別的映像，摘要才釘得住拉到的是哪一份 |
| 登入密鑰 | 只從既有的 Secret 讀（預設 `arcade-jwt` 的 `jwt_secret`），各款共用；套件不產生也不收值。名稱限 Kubernetes 資源名稱的格式，範本加引號 | 同上「憑證」那列 |
| 探針 | 啟動與存活看 `/healthz`；就緒看 `/readyz`（每 5 秒、等 4 秒、連 3 次，同單元的健康檢查） | 排空時 `/readyz` 回 503；存活若看它會把排空中的 Pod 殺掉 |
| 停止 | 先等 5 秒（`preStop` 的內建 sleep）再送 SIGTERM；停止寬限大於「等待 + 關機總期限」 | 見下方「為什麼停止前要等」 |
| 資源 | 別款 128 MiB、半顆 CPU、`GOMEMLIMIT=96MiB`、關機 30 秒、寬限 45 秒；搶記憶體 256 MiB、一顆 CPU、關機 120 秒、寬限 150 秒 | 兩份單元範本；`test.sh` 比對，改一邊沒改另一邊就紅 |
| 安全 | 非 root（65532）、唯讀根檔案系統（`/tmp` 掛 16 MiB 的 emptyDir）、拿掉全部權能、不升權、seccomp RuntimeDefault、不掛服務帳號權杖 | Pod Security「restricted」；`kind.test.sh` 在強制 restricted 的命名空間實跑 |
| 換版 | 一個副本；`maxSurge 1`、`maxUnavailable 0`：新的就緒了才停舊的 | 主機上 a/b 兩個位子的做法 |
| 對外 | Service 一律 ClusterIP，類型不開放設定（範本寫死；values 寫了 `service.type` 會被當成打錯的欄位擋下），80 轉容器的 8080 | 叢集上不對外開；驗證經 port-forward。對外開會用明文繞過 edge 的 TLS，來源也變成節點位址，每 IP 的登入限流失效 |

部署端用 `--skip-schema-validation` 關掉結構描述時，範本自己也守住：服務類型寫死、映像摘要與遊戲名稱在範本裡驗格式，其他每個值都加引號、轉整數或經 `toYaml`，只能是一個值。值帶換行時沒加引號就會變成 YAML 結構，曾經可以多塞一份 LoadBalancer 的 Service 或塞進 privileged（#111 資安審查）。`test.sh` 的「繞過結構描述」幾項走訪 `values.yaml` 的每個值，各換成帶換行的字串，新加的欄位自動涵蓋；範本讀了 `values.yaml` 沒宣告的欄位就走訪不到，所以新欄位一律寫進 `values.yaml`（結構描述本來也這樣要求）。

和主機的差別只有三處：叢集上沒有 edge-caddy（`MR_TRUSTED_PROXIES` 預設不設，伺服器只看連線的對端）、沒有資料庫（搶記憶體用記憶體儲存）、停止前多等 5 秒。

### 為什麼副本數只能是 1

房間在單一行程的記憶體裡：配對打到一個 Pod、WebSocket 落到另一個 Pod 就找不到房間。主機上靠 edge-caddy 用 cookie 把同一個玩家送回同一個位子；
叢集上要多副本得先有同樣的轉送，不在這次驗證的範圍。`values.schema.json` 擋 `replicas` 不是 1。

### 為什麼停止前要等

Pod 開始終止和轉送規則（EndpointSlice、kube-proxy）拿掉它是同時發生的。沒有局在打的伺服器收到 SIGTERM 後幾毫秒就關掉連接埠，
規則還沒更新的那段時間送進來的連線會被拒。kind 實測：沒有等待時，滾動更新期間每 0.2 秒打一次首頁，兩款各有 1、3 次連不上；加了 5 秒等待後是 0 次（`kind.test.sh` 的報告）。
映像沒有 shell，所以用 Kubernetes 內建的 `preStop.sleep`（1.30 起預設開啟，docs/references.md「Kubernetes」）。
主機不需要：edge-caddy 對一般請求設了 `lb_try_duration 5s`，連不上會改送另一個位子。

## 指令

```bash
deploy/helm/test.sh        # 靜態檢查（不需要叢集，CI 的 image workflow「bundle」job 會跑）
deploy/helm/kind.test.sh   # 本機 kind 叢集實跑：結構、restricted、部署、L6、滾動更新、強制刪 Pod
```

- 工具都鎖在 `tools/k8s/go.mod`（Helm 4.3.3、kind 0.33.0），用 `go -C tools/k8s tool helm …` 執行，不全域安裝。kubectl 用 kind 節點容器裡的那一份。
- `kind.test.sh` 預設用 podman（`DOCKER=docker` 換），`IMAGE` 沒給就先 `make -C deploy image`；同時跑多份時用 `PORT_OFFSET` 錯開 port-forward 的埠（預設 18080 起）。
  L6 需要的工具見 `deploy/smoke/l6.sh` 檔頭；`HELM_KIND_L6=0` 略過。`HELM_KIND_KEEP=1` 留著叢集除錯。
- 叢集的 Kubernetes 版本是 1.37.0，同 EKS 標準支援的最新版。

部署到叢集（EKS 上由 workflow 做，見 docs/eks-validation.md）：

```bash
go -C tools/k8s tool helm upgrade --install arcade "$PWD/deploy/helm/arcade" --namespace arcade \
  --set image.repository=<倉庫> --set image.tag=sha-<7> --set image.digest=sha256:<摘要> \
  --set "games={$(deploy/ci/services.sh next games | tr ' ' ,)}" --wait
```

命名空間與 `arcade-jwt` 這個 Secret 要先有；命名空間建議標 `pod-security.kubernetes.io/enforce=restricted`。

## 已知限制

- 只有一個副本：強制刪 Pod 或節點掛掉時，新 Pod 就緒前（kind 實測約 4 秒）打不到，進行中的局斷線。主機上同樣是一款一個在服務的位子。
- 沒有 Ingress 或負載平衡器：叢集上的服務不對外。對外的網址、TLS、`/metrics` 擋法都還是主機的 edge-caddy 在做；要在叢集上對外，得另外處理 `deploy/README.md`「多款遊戲的網址怎麼分」那一整套。
- 搶記憶體不接資料庫：叢集上的成績與帳本不落庫，每次部署清空。
