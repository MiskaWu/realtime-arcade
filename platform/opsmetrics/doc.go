// Package opsmetrics 是各款遊戲統計端點的 HTTP 外殼（SPEC §2）：營運金鑰、內容格式、本文上限、資料範圍、
// 同時查詢的名額與 §7 的錯誤都在這裡做一次。遊戲只實作 Backend（Describe 與 Query），用 Routes 經 platform/svclink 掛上監聽。
// 規格在同目錄的 SPEC.md。
package opsmetrics
