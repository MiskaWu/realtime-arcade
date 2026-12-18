# D 內部連線憑據的到期提醒：驗收條件

來源：協調線 2026-12-18 指派。擁有者 2026-12-18 對「要我讓系統在到期前兩週自動開一張提醒嗎」回「可以」。
依據是 [ADR-0006](../adr/0006-platform-to-game-link.md) 決策 10：憑據 90 天到期、整組重發，到期提醒原本列在「後續待決」。
做法：
- 營運後台把它正在用的那份憑據的到期日，放進健康檢查的回應。
- 每天一次的排程讀預備站與正式站的到期日，剩 14 天以內就在 GitHub 開一張 issue，讀不到也開一張。

同一次 `scripts/svc-certs.sh` 產的整組到期日相同，所以營運後台這份就代表那一組。

不在這裡：決策 10 的另一半（GM 頁與 `/metrics` 顯示剩餘天數）還沒做，留在 ADR-0006「後續待決」。

| # | 條件 | 檢查方式 |
|---|---|---|
| CE1 | 憑據包的到期時刻（`svclink.Bundle.Expiry`）取葉憑證與 CA 較早的那個：CA 比葉憑證早到期時取 CA 的，晚到期時取葉憑證的。理由是過了任何一張的期限，`LoadBundle` 都不再收這份憑據 | `TestBundleExpiryIsEarlierOfLeafAndCA` |
| CE2 | 營運後台載入了自己的內部連線憑據時，健康回應帶標頭 `Svclink-Not-After: <UTC 日期>`（`2006-01-02` 格式，取 CE1 的到期時刻）。涵蓋三條路徑：edge 轉進來的根路徑 `/readyz`、`/healthz`，以及直接連服務的 `/backoffice/healthz`。<br>內文照舊是 `ok`；只給日期，不帶時刻、序號、身分或任何其他憑證內容。<br>沒載入憑據時不帶這個標頭：示範模式，或一款都沒打開 | `TestHealthCarriesLinkNotAfter`、`TestLiveModeHealthCarriesLinkNotAfter`、`TestDemoModeHealthHasNoLinkNotAfter` |
| CE3 | 排程腳本 `scripts/svc-cert-expiry.sh` 怎麼決定要查什麼：<br>- **環境**：照依環境的秘密表（`deploy/bundle/secrets.tsv`）上有 `backoffice` 的 `svc_backoffice` 的環境，不寫死（目前是預備站與正式站）。<br>- **網域與專案**：從部署 workflow 讀，預備站是 `image.yml` 的 `NEXT_DOMAIN`、`NEXT_PROJECT`，正式站是 `release.yml` 的 `PROD_DOMAIN`、`PROD_PROJECT`；讀不到就失敗，不猜。<br>- **換發指令的名單**：那個環境秘密表上每一個 `svc_` 的服務。<br>- **標頭名稱**：和營運後台送的那個一致 | `scripts/svc-cert-expiry.test.sh`「環境與名單」幾條；`TestExpiryScriptReadsTheHeaderWeSend` |
| CE4 | 門檻是剩 14 天以內：剩 15 天不開；剩 14 天、0 天（今天到期）與已過期都開一張 issue。<br>標題寫環境與到期日。內文寫剩幾天或過期幾天，以及換發步驟：重跑 `scripts/svc-certs.sh <專案> <名單>` 那一行，再部署一次 | `scripts/svc-cert-expiry.test.sh`「門檻」幾條 |
| CE5 | 讀不到到期日也開一張（每個環境一張固定標題），內文寫原因，不安靜跳過。讀不到的情況：連不上或不是 200、沒有標頭、標頭不只一個、日期格式不對或不是真的日期 | `scripts/svc-cert-expiry.test.sh`「讀不到」幾條 |
| CE6 | 開 issue 的規則：<br>- 同一個標題已經開著就不再開；別的環境或別的到期日照開。<br>- 列 issue 或開 issue 失敗時排程紅，不當成沒事 | `scripts/svc-cert-expiry.test.sh`「不重開」與「開不成」幾條 |
| CE7 | workflow `.github/workflows/svc-cert-expiry.yml` 的規格：<br>- **觸發**：每天一次加手動。<br>- **權限**：頂層 `permissions: {}`；job 只有 `contents: read`（給 checkout）與 `issues: write`。<br>- **action**：釘完整 SHA，checkout 不留憑證。<br>- **秘密**：不引用任何秘密，只用自動的 `github.token`。<br>- **治理檢查**：觸發、shell 與秘密的檢查都過 | `scripts/svc-cert-expiry.test.sh`「workflow」幾條；`make lint-ci`、`scripts/check-workflow-secrets.sh` |
