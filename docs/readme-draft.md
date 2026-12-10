# README 首屏草稿

給協調線合入 README 用。`【待量：…】`、`【待擁有者提供：…】` 是**還不能發布**的佔位標記：合入前必須全部換成結果檔的數字或擁有者提供的事實。I1 要求首屏沒有 TBD，所以任何一個標記還在，就不能合入。

**連結前綴**：本檔放在 `docs/` 下，檔內的相對連結以 `docs/` 為基準（例如 `../games/…`、`roles.md`）。合入根目錄 README 時，`../` 要拿掉、同在 `docs/` 的檔案要加 `docs/` 前綴，合入後逐一確認連結存在。

寫作規則：不寫倍數；數字只來自結果檔；效能數字只用專案租用的雲端機器量到的。

---

<!-- 以下是首屏草稿本文 -->

# Realtime Arcade

即時多人 H5 遊戲平台：同一套憲法、模組與驗證流程，量產多款遊戲。所有遊戲只用遊戲內積分，**不儲值、不兌換、不碰現金**。

**試玩：** 【待量：預備或正式網址，來自部署結果】　**影片：** 【待量：自動錄影連結】

## 這是什麼

一個人加數個 AI 模型，在一個 monorepo 裡做出的遊戲平台：

- 《搶記憶體》：四人同房的即時射擊。伺服器權威、確定性模擬；每局結束後，玩家可以在瀏覽器用公開的種子自己重算整局。
- 【待量：老虎機、百家樂是否合併；以實際上架的遊戲為準，只列已通過驗收的】
- 平台模組：訪客登入、連線層、積分帳本、可驗算亂數、營運後台。【待量：以實際合併的模組為準】

## 數字

| 項目 | 結果 | 出處 |
|---|---|---|
| 規格到可玩的時數（每款） | 【待量：結果檔】 | 【待量：結果檔連結】 |
| 新增一款的邊際成本 | 【待量：第二款老虎機的時數與程式行數】 | 【待量】 |
| 理論 RTP 與實際 RTP | 【待量：數學報告】 | 【待量】 |
| 重複結算、帳本對帳差額 | 【待量：演練結果檔】 | 【待量】 |
| 容量（租用的雲端機器） | 【待量：機型、commit 與結果檔】 | 【待量】 |

每個數字都連到結果檔；沒量到的不放進來。

## 請試著弄斷它

1. 開啟試玩網址，打一局《搶記憶體》。
2. 中途開關一次飛航模式，看畫面如何回到同一座位。**規劃中，現在不成立**：依據是 [netcode.md §9](../games/memory-rush/docs/spec/netcode.md)，重連退避為 250 ms、500 ms、1 s、2 s，同一局最多 5 次，加起來約 5 秒就放棄；前端沒有把房間憑證存進瀏覽器儲存，重新整理就丟座位（讀規格與程式得到，未實跑）。重連驗收報告顯示通過後才能留下這一步，否則拿掉。
3. 局終按「我要驗牌」，看瀏覽器自己重算的 6 項是否全部吻合。
4. 想找證據：被擋下的 PR 與審查結論見 【待量：連結】；每款的驗收報告見 【待量：連結】。

【待量：步驟以預備環境實際可操作為準，合入前請有人照著做一次】

## 五分鐘導覽

| 想看 | 去哪 |
|---|---|
| 規則與 RTP 證明 | [game-rules.md](../games/memory-rush/docs/spec/game-rules.md) |
| 同步與重連設計 | [netcode.md](../games/memory-rush/docs/spec/netcode.md) |
| 憲法與機器強制手段 | [CONSTITUTION.md](../CONSTITUTION.md) |
| 一個人加 AI 扮演的角色 | [roles.md](roles.md) |
| 觀點：AI 如何改變遊戲開發流程 | [viewpoint.md](viewpoint.md)（草稿，部分數字待量） |
| 做事方式與踩過的錯 | [lessons.md](lessons.md) |

## 合併與上架怎麼把關

- 合併到 `main`（**規劃中，現在還不是這樣**）：規劃是必要檢查全綠，且由另一個全新環境的審查代理審過。現在 `main` 上還沒有審查 workflow，已合併的 PR 沒有經過這道審查。合入 README 時，只有在審查 workflow 已合併、且有一個實際被它擋下的 PR 可連結時，才能改成現在式。
- 上架（**規劃中**）：擁有者試玩後，在 GitHub 的 `prod` 環境按「核准部署」。上架 workflow 合併前不能寫成現況。
- 誠實說明：AI 代理使用擁有者的 GitHub 身分。審查與核准是流程規則加減速帶，不是技術隔離。目前還沒有審查把關就合併過 PR，這件事會記在開發紀錄裡。

## 已知限制

- 《搶記憶體》的畫面目前是程式繪製的占位；手感調校需要真人在弱網路上試玩，尚未做。
- 換版期間，舊版本上的房間無法重連。【待量：以部署實作為準，沒有做排空就改寫】
- 所有 AI 角色沒有真實玩家資料；營運後台裡的玩家資料標示為「模擬族群」。
- 生成素材用於公開 repo 的授權條件仍在查證，素材聲明寫「AI 生成，來源見清單」。【待量：授權查證結果】
- 本表的效能數字只來自專案租用的雲端機器；先前在開發機上量到的數字已移除。

## SinShot

【待擁有者提供：SinShot 的五行事實。本草稿不自行撰寫任何事實。】

寫入規則（給合入的人）：以 SinShot 為名稱，英文名對外；不自稱官方或工作室；只放擁有者提供的五行。

---

## English summary

<!-- 合入前請擁有者確認事實；數字一律待量 -->

Realtime Arcade is a monorepo for real-time multiplayer H5 games, built by one person working with several AI models. Every game uses in-game points only: no top-ups, no redemption, no cash.

The first game, Memory Rush, is a four-player real-time shooter with a server-authoritative, deterministic simulation. After each round, the player's browser can recompute the whole round from a published seed and check it.

The repository is organised in layers: one constitution for the whole repo, one rules file per game, and shared platform modules. Each rule is meant to be enforced by a script, a test or CI. Planned (not yet in place): pull requests reviewed by a separate AI reviewer that has not seen how the code was written, merging only on green checks, and releasing a game only after the owner plays it and approves the deployment. There is no review workflow on the main branch yet, and some pull requests have already been merged without that review. The AI agents act under the owner's GitHub identity, so these gates will be process rules and speed bumps, not technical isolation.

Numbers (time from spec to playable, marginal cost of adding a game, measured RTP, capacity on rented cloud machines) will be added from result files only: [pending measurement]. Known limitations are listed in the README. See [roles.md](roles.md) for who or what did which job, and [viewpoint.md](viewpoint.md) for the working notes on how AI changes the game development process (outline only for now).
