// Package svclink 是平台服務（GM、營運後台）與遊戲之間的內部連線：專案自己的 CA 發的雙向憑證、
// 每個監聽只收一類呼叫端、資料範圍綁在監聽上、寫入帶預期的位子與開機編號（ADR-0006 決策 2、3、7、8、9、10）。
//
// 各服務不自己組 tls.Config：TLS 1.3、握手時比對葉憑證的 SAN（不退回 CN）、EKU 依角色、不跟轉址、不吃代理環境變數、
// 有逾時，都寫死在這裡。只用標準函式庫與 platform/sourcelimit。
package svclink

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// 哨兵錯誤。呼叫端用 errors.Is 比對。
var (
	// ErrConfig 是設定或憑據不合規則：建立時就失敗，不帶著錯的設定跑。
	ErrConfig = errors.New("svclink 的設定不合規則")
	// ErrExpired 是憑據的其他檢查都過、只是葉憑證或 CA 過了有效期（LoadBundle）。同一個錯誤也是 ErrConfig。
	// 給想在憑據到期之後照常啟動、只是不開內部監聽的呼叫端分辨用；還沒生效、或過期又有別處不對，都不是它。
	ErrExpired = errors.New("憑據過期")
	// ErrNotDelivered 是請求一定沒送到：解析不到位址、連線被拒、握手失敗。可以換位子。
	ErrNotDelivered = errors.New("請求沒有送到")
	// ErrMaybeDelivered 是握手成功之後才失敗：請求可能已經送到（逾時、讀回應失敗、TLS 1.3 下伺服器拒絕用戶端憑證）。
	// 寫入不換位子，用同一個 Idempotency-Key 打回同一個位子（ADR-0006 決策 7）。
	ErrMaybeDelivered = errors.New("請求可能已經送到")
	// ErrTargetChanged 是遊戲回 412：位子或開機編號和寫入帶的預期不同，遊戲在套用之前就拒絕了。
	// 前一次同一個 Idempotency-Key 的寫入有沒有套用仍然不知道（ADR-0005 決策 3「結果不明」）。
	ErrTargetChanged = errors.New("目標的位子或開機編號已經改變")
)

// Identity 是固定身分：<名稱>.<專案>.internal（ADR-0006 決策 2）。遊戲用遊戲的 id，呼叫端用 gm、backoffice、internal。
// 名稱只用來比對憑證的 SAN，跟名稱解析查到哪個位址無關。
type Identity string

const labelMax = 40

var identityRE = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?\.[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?\.internal$`)

// parts 是身分的名稱與專案兩段；寫法已經檢查過才呼叫。
func (id Identity) parts() (name, project string) {
	name, rest, _ := strings.Cut(string(id), ".")
	project, _, _ = strings.Cut(rest, ".")
	return name, project
}

// ParseIdentity 檢查 s 是不是固定身分的寫法：兩段各 1 到 40 個小寫英數或連字號、頭尾不是連字號，再接 .internal。
func ParseIdentity(s string) (Identity, error) {
	if !identityRE.MatchString(s) {
		return "", fmt.Errorf("%w：身分「%s」要寫成 <名稱>.<專案>.internal，每段 1 到 %d 個小寫英數或連字號", ErrConfig, s, labelMax)
	}
	return Identity(s), nil
}
