# 服務拓樸

一張圖看清楚：玩家從哪進來、每款遊戲跑在哪、後台怎麼讀資料與改積分、程式怎麼一路送到預備與正式環境。
圖上每個框後面都有出處（路徑），讀者可以逐條對照。帳號、位址、金鑰一律不寫在這裡（[憲法](../CONSTITUTION.md)第 15 條）。

![服務拓樸](img/architecture.png)

上圖由下面的 Mermaid 產生（原始檔 [img/architecture.mmd](img/architecture.mmd)）；實線是現在已經在跑或已合併的路徑，虛線是進行中或平行驗證。

```mermaid
flowchart LR
    P["玩家瀏覽器"] --> CF["Cloudflare 代理"]
    CF --> EC

    subgraph HOST["自建多租戶 AWS 主機（podman）"]
        EC["edge-caddy<br/>每款在 /遊戲名/ 底下"]
        subgraph NEXT["預備環境 arcade-next"]
            LOBBY["大廳 /<br/>（進行中）"]
            MR["搶記憶體<br/>a / b 兩個位子換版"]
            BA["百家樂<br/>a / b 兩個位子換版"]
            SL["老虎機<br/>a / b 兩個位子換版"]
            OPS["營運後台 /backoffice/<br/>只讀統計（進行中）"]
            GM["GM 後台 /gm/<br/>經帳本調整積分（進行中）"]
            PG[("PostgreSQL<br/>只在專案內部網路")]
        end
        PS["Parameter Store<br/>同步成 podman secret"]
    end

    EC --> LOBBY
    EC --> MR
    EC --> BA
    EC --> SL
    EC --> OPS
    EC --> GM
    MR --> PG
    OPS -. "統計埠（唯讀）" .-> MR
    OPS -. "統計埠（唯讀）" .-> BA
    OPS -. "統計埠（唯讀）" .-> SL
    GM -. "GM 監聽（雙向憑證，只在預備環境）" .-> BA
    PS -. 密鑰 .-> NEXT

    subgraph CI["GitHub Actions"]
        BUILD["建 arm64 映像<br/>只拿最小權限"]
        DEP["OIDC 換短期憑證<br/>推映像、部署"]
        L6["部署後 L6 冒煙<br/>bot 一局＋手機錄影"]
        REL["release.yml<br/>擁有者核准 prod 才部署"]
    end

    BUILD --> DEP --> NEXT
    DEP --> L6
    L6 --> REL --> PROD["正式環境 arcade<br/>成功才打版本號"]

    EKS["EKS 平行驗證<br/>同一份映像、Helm 套件"]
    DEP -. 同映像 .-> EKS
```

## 出處

| 項目 | 說明 | 出處 |
|---|---|---|
| Cloudflare 與 edge-caddy | 玩家經 Cloudflare 代理進來；edge-caddy 只信任 Cloudflare 的網段，並覆寫來源位址標頭，伺服器只在對端是 edge-caddy 時才讀它 | [deploy/bundle/templates/site.caddy](../deploy/bundle/templates/site.caddy)、[deploy/README.md](../deploy/README.md)「和平台的約定」 |
| 每款在 /遊戲名/ 底下 | 剝掉前綴再轉給伺服器，根目錄暫時轉址，`/metrics` 與 `/debug` 一律擋 | [deploy/README.md](../deploy/README.md)「多款遊戲的網址怎麼分」 |
| a / b 兩個位子換版 | 新位子就緒了才停舊位子；排空中的位子仍收得到帶它 cookie 的重連 | [deploy/README.md](../deploy/README.md)、[deploy/helm/README.md](../deploy/helm/README.md)「換版」 |
| 三款遊戲各一個伺服器 | 同一份映像，每款一個執行檔，前端由該款伺服器提供；收哪些遊戲讀 `game.mk` 的能力宣告 | [deploy/README.md](../deploy/README.md)「映像」、`games/<遊戲>/game.mk` |
| 營運後台 /backoffice/ | 只經各款的統計介面取資料，不連任何遊戲的資料庫；介面是 `arcadeops.v1`；頁面進行中 | [ADR-0002](adr/0002-ops-backoffice.md)、[platform/opsmetrics/SPEC.md](../platform/opsmetrics/SPEC.md) |
| GM 後台 /gm/ | 經 `platform/ledger` 記複式帳、稽核紀錄以雜湊串起、超過門檻要第二人核准；正式環境一律拒絕寫入；目前只接百家樂；頁面進行中 | [ADR-0005](adr/0005-gm-backoffice.md)、[platform/gm/README.md](../platform/gm/README.md) |
| PostgreSQL | 只在專案內部網路，目前只有搶記憶體用；百家樂與老虎機的帳在記憶體，部署會清空 | [deploy/README.md](../deploy/README.md)「新遊戲的伺服器要配合什麼」 |
| Parameter Store 與 podman secret | 平台每次部署把 `/專案/名稱` 同步成 podman secret，值不進 repo | [deploy/README.md](../deploy/README.md)「podman secret」那段 |
| 建映像與部署 | 在 arm64 機器上原生建映像；推映像與部署用 OIDC 換短期憑證，建置與拿權杖的步驟分在不同 job | [.github/workflows/image.yml](../.github/workflows/image.yml) |
| L6 部署後冒煙 | 對每款跑 bot 一局與手機尺寸的真人操作，錄影與截圖當產物 | [deploy/smoke/l6.sh](../deploy/smoke/l6.sh)、[deploy/README.md](../deploy/README.md)「L6 部署後冒煙」 |
| 正式環境 | `release/manifest.json` 變更合併後觸發；擁有者核准 `prod` 環境才部署；部署成功才打 `v*` 版本號 | [.github/workflows/release.yml](../.github/workflows/release.yml) |
| EKS 平行驗證 | 同一份映像換成 Kubernetes 的 Deployment 與 Service，只能一個副本、只能叢集內部連線 | [deploy/helm/README.md](../deploy/helm/README.md)、[ADR-0001](adr/0001-monorepo-platform.md) |

## 現況與限制

- 大廳、營運後台與 GM 後台的頁面還在進行中，圖上標了「進行中」；已合併的是它們背後的協定、權限表與帳本（見 [README 的七項主張](../README.md#七項主張與目前的證據)）。
- 預備環境每次 `main` 更新就重部署，百家樂與老虎機的資料放記憶體，所以每次部署都會清空。
- 圖上的 GM 只接百家樂：老虎機與搶記憶體的 GM 監聽還沒有；百家樂那條要等 ADR-0006 的實作。
- 正式環境還沒有用過；上架流程已寫好，等擁有者核准。
