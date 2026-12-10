# 測試向量的來源

兩款遊戲現有向量的副本，期望值都不是從本模組算出來的。

| 檔案 | 來源 | 內容 |
|---|---|---|
| `prf_vectors.json` | `games/memory-rush/shared/testdata/prf_vectors.json`，逐位元組複製（`games/memory-rush/cmd/genvectors` 產生） | 40 筆：`PRF`、`Uniform`、`PPM` |
| `commit_vectors.json` | 百家樂 `games/baccarat/shared/testdata/deal_vectors.json` 的 64 筆（`shared/gen_deal_vectors.py` 照規格另寫一份算出）與搶記憶體 `market_vectors.json` 的 4 筆，只取種子、承諾與 stream 1 的前 6 個 PRF | 68 筆承諾、384 個 PRF |

`commit_vectors.json` 的抽取指令（在 repo 根目錄跑）：

```bash
jq -n --slurpfile b games/baccarat/shared/testdata/deal_vectors.json --slurpfile m games/memory-rush/shared/testdata/market_vectors.json '[($b[0].vectors[] | {source: "baccarat/deal_vectors.json", seed, commit, prf}), ($m[0][] | {source: "memory-rush/market_vectors.json", seed, commit, prf: []})]'
```

遊戲的向量重產時（規則改了），這兩份不跟著改：本模組的輸出不隨遊戲規則變。兩款換用本模組之後，遊戲自己的向量測試也會經過本模組，等於再釘一次。
