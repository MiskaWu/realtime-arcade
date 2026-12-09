# M 連資料庫不接受明文密碼：驗收條件

來源：協調線 2026-12-10 派工（擁有者：「照常部署先緩解」）。部署線在本機重現：共用主機上任何容器都能登記同名的網路別名，搶記憶體伺服器查「<專案>-db」時可能連到冒名的一方。根治在部署基礎設施（擁有者處理）；repo 內兩層緩解，部署線把資料庫位址寫死，這一項是伺服器端只走 SCRAM。規則寫在 [backend.md](../backend.md) §3「設定」，查證在 [references.md](../references.md)「pgx v5.13.0 限制資料庫驗證方式」。

| # | 條件 | 檢查方式 |
|---|---|---|
| N1 | 資料庫要求明文密碼時，`store.OpenPostgres` 失敗，對方收不到任何位元組（密碼沒有送出） | 單元（`postgres_auth_test.go`：假的 PostgreSQL，記下收到的每個位元組） |
| N2 | 資料庫要求 MD5 時同 N1，連雜湊也不送 | 同上 |
| N3 | 資料庫不要求驗證就放行時，`store.OpenPostgres` 失敗 | 同上 |
| N4 | 連線字串的 `require_auth`、環境變數 `PGREQUIREAUTH` 都放寬不了；`sslmode=prefer` 而對方不支援 TLS、退回明文連線時一樣擋 | 同上 |
| N5 | 真的 PostgreSQL（`make db-up` 與 CI 用的同一個映像）照常連得上，而且這條連線是用 SCRAM 驗證的 | L3（`postgres_auth_integration_test.go`：`SYSTEM_USER` 以 `scram-sha-256:` 開頭）；L3 的儲存契約測試照常通過 |
| N6 | pgx 的設定、擋在哪一步、版本差異與出處登記在 references.md | 讀文件 |
