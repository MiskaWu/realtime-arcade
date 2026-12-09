---
name: lesson
description: 把一類錯誤記成一條教訓（新增 docs/lessons/<編號>.md），並盡可能補成 lint、測試、CI 或 hook。修完 bug、審查抓到問題、或同類錯誤第二次出現時使用。
argument-hint: "<發生了什麼>"
disable-model-invocation: true
---

發生的事：$ARGUMENTS

依 `docs/lessons.md` 的流程：

1. 確認已有能重現的測試（沒有就先寫，並確認它在修正前失敗）。
2. 歸類：這是哪**一類**錯誤？列出同類的其他可能位置（用 Grep 找）。
3. 選強制手段，優先順序：lint 規則 → 測試（性質／向量／黃金）→ CI 腳本 → hook → 寫進 AGENTS.md「容易踩的地方」。說明選擇理由；無法自動化要說為什麼。
4. 實作該強制手段，並證明它能擋下原本的錯誤（貼出它在舊程式上失敗的輸出）。
5. 依 `docs/lessons.md` 的範本新增 `docs/lessons/<編號>.md`（一條一檔，檔名就是標題的編號、不補零，例如 `L-001.md`、`L-1500.md`；不要寫回 `docs/lessons.md`）。編號照 `docs/handoff/04-lanes.md`「減少衝突的設計」的分段，在本線的段內遞增、不重用。狀態填「已強制／部分強制／僅慣例」，寫完跑 `scripts/check-lessons.sh`。
6. commit 訊息包含 `Lesson: L-xxx`。
