# 效能結果檔

`make verify-l5` 與 `make bench-report` 的輸出放這裡，README 指標表由 `make perf-report` 從這裡產生（憲法第 8 條）。

- 只提交在專案租用的雲端機器上量的結果。結果檔的 `env` 要有 `instance_type`（雲端機型）、`os`、`go`、`commit`、`command` 與量測時間，
  `commit` 不得是 `-dirty`、要存在於 git 歷史；`scripts/check-metrics-table.sh` 在 CI 檢查。
- `make bench-report` 由 `PERF_INSTANCE_TYPE` 帶入機型；L5 壓測的結果檔由演練線補上機型欄位。
- 2026-12-05 量的結果已從檔案樹移除，改為只採用專案租用的雲端機器量測。
