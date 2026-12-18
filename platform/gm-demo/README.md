# gm-demo：GM 後台的示範那一份

部署成自己的平台服務 `gm-demo`（網址 `/gm-demo/`），給沒有帳號的人點示範身分走一遍 GM 後台（[ADR-0007](../../docs/adr/0007-gm-prod.md) 第 4 題乙、B5；驗收 [b-gm-demo-service](../../docs/acceptance/b-gm-demo-service.md)）。

- 程式是 GM 的：`cmd/server/main.go` 只呼叫 [`platform/gm/server`](../gm/server) 的 `Run(server.Demo(), …)`。這個目錄存在，是因為部署工具每個服務編自己的 `platform/<id>/cmd/server`（`deploy/ci/services.sh`），映像裡是 `/app/gm-demo/server`。
- 只跑示範：`MR_GM_MODE` 只能沒設或 `demo`；給了正式帳號、稽核紀錄的資料夾、憑據或任何遊戲的 GM 監聽埠就起不來。沒有正式帳號、沒有遊戲的位址，資料只在記憶體、每次部署清空。
- 部署單元在 `deploy/bundle/services/gm-demo/`：沒有秘密、沒有卷、沒有依環境的設定（範本檢查擋）。
- 行為、設定與頁面的說明都在 [platform/gm/README.md](../gm/README.md)。
