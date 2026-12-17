# D 老虎機的部署後演練（預備站）：驗收條件

來源：協調線 2026-12-18 指派。預備站的營運後台已接上老虎機的統計（[d-backoffice-real](d-backoffice-real.md) BR15），但部署後沒有演練，那一區一直沒有數字：公開頁只有演練 bot 的列（[ADR-0002](../adr/0002-ops-backoffice.md) §8），每次部署又從零重算。
做法照百家樂與搶記憶體（BR14、BR16）。老虎機是單人，演練 bot 用自己的帳戶與局紀錄，不影響真人（`games/slots/RULES.md`「演練與真人不同房」）。

不在這裡：bot 收 `--timeout`、一輪轉幾局、五款怎麼輪（老虎機線，分支 `s2/slots-drill-bot`）；正式站的那一半（d-backoffice-real BR17、BR19，分支 `d/backoffice-prod`）。

**合併的前提**：老虎機的 bot 先合併；擁有者把同一把憑證放進 Parameter Store `/arcade-next/drill_key_slots` 與 GitHub 的 repo secret `ARCADE_NEXT_DRILL_KEY_SLOTS`。Parameter Store 少了，預備站部署整次失敗；GitHub 少了，或 bot 還不收 `--timeout`，`drill-next` 失敗（網站照常）。

| # | 條件 | 檢查方式 |
|---|---|---|
| SD1 | 預備站的老虎機單元掛自己的演練憑證（`drill_key_slots` → `MR_DRILL_KEY`）；平台服務（兩個後台）沒有任何演練憑證；正式包不變 | `deploy/bundle/check.test.sh`、`site-check.test.sh` |
| SD2 | `image.yml` 的 `drill-next` 把 `ARCADE_NEXT_DRILL_KEY_SLOTS` 接給演練；表上給了演練憑證的每一款，那個環境的 workflow 都要接到對應的秘密，漏接在 PR 就紅，不等部署完才發現 | `deploy/smoke/drill.test.sh`（表與 workflow 對照） |
| SD3 | 這把憑證在 workflow 秘密的允許清單，只准在 `image.yml` 引用；沒列的一款照舊擋 | `scripts/check-workflow-secrets.test.sh`、`scripts/check-workflow-secrets.sh` |
| SD4 | 部署後：`drill-next` 三款都綠、在 20 分鐘上限內跑完；預備站營運後台的老虎機區有這一版的演練，五款都有局數與實際 RTP。判定是「樣本不足」屬於預期：容許帶要 10,000 筆有效樣本（SPEC §6.1.1），不為了它加量 | 合併後第一次部署的 `drill-next`、預備站頁面 |
