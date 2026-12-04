---
name: lesson
description: 把一類錯誤記進 docs/lessons.md，並盡可能補成 lint、測試、CI 或 hook。修完 bug、審查抓到問題、或同類錯誤第二次出現時使用。
argument-hint: "<發生了什麼>"
disable-model-invocation: true
---

發生的事：$ARGUMENTS

依 `docs/lessons.md` 的流程：

1. 確認已有能重現的測試（沒有就先寫，並確認它在修正前失敗）。
2. 歸類：這是哪**一類**錯誤？列出同類的其他可能位置（用 Grep 找）。
3. 選強制手段，優先順序：lint 規則 → 測試（性質／向量／黃金）→ CI 腳本 → hook → 寫進 AGENTS.md「容易踩的地方」。說明選擇理由；無法自動化要說為什麼。
4. 實作該強制手段，並證明它能擋下原本的錯誤（貼出它在舊程式上失敗的輸出）。
5. 依範本在 `docs/lessons.md` 新增條目（編號遞增），狀態填「已強制／部分強制／僅慣例」。
6. commit 訊息包含 `Lesson: L-xxx`。
