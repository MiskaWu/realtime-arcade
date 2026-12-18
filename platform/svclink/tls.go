package svclink

import (
	"crypto/tls"
	"errors"
	"fmt"
	"time"
)

// errPeer 是握手時對方的憑證不合規則。只在握手失敗的原因裡出現，不對外。
var errPeer = errors.New("對方的憑證不合規則")

// tlsConfig 組出這一端的 TLS 設定：只有 TLS 1.3、只信專案 CA、對方的身分與用途固定（ADR-0006 決策 2）。
// 標準驗證（鏈、有效期、伺服器名稱、用途）之外，VerifyConnection 再比對葉憑證的形狀與簽它的 CA；兩邊都過才算握手成功。
// 時鐘用 now（測試換成假時鐘）。不做工作階段恢復：每條連線都重新驗一次憑證。
func (b *Bundle) tlsConfig(peer Identity, now func() time.Time) *tls.Config {
	peerRole := RoleClient
	if b.role == RoleClient {
		peerRole = RoleServer
	}
	c := &tls.Config{
		MinVersion:             tls.VersionTLS13,
		MaxVersion:             tls.VersionTLS13,
		Certificates:           []tls.Certificate{b.cert},
		Time:                   now,
		SessionTicketsDisabled: true,
		NextProtos:             []string{"http/1.1"},
		VerifyConnection: func(cs tls.ConnectionState) error {
			return b.verifyPeer(cs, peer, peerRole)
		},
	}
	if b.role == RoleServer {
		c.ClientAuth = tls.RequireAndVerifyClientCert
		c.ClientCAs = b.roots
	} else {
		c.RootCAs = b.roots
		c.ServerName = string(peer)
	}
	return c
}

// verifyPeer 在標準驗證之後再比對一次：對方葉憑證的形狀（恰好一個 DNS SAN 且等於 peer、用途恰好是對方角色那一個、不是 CA）、
// 鏈恰好是「葉憑證、專案 CA」兩層，而且那張 CA 就是自己包裡的那一張。
func (b *Bundle) verifyPeer(cs tls.ConnectionState, peer Identity, peerRole Role) error {
	if len(cs.PeerCertificates) == 0 {
		return fmt.Errorf("%w：沒有出示憑證", errPeer)
	}
	if err := checkLeaf(cs.PeerCertificates[0], peer, peerRole); err != nil {
		return fmt.Errorf("%w：%w", errPeer, err)
	}
	for _, chain := range cs.VerifiedChains {
		if len(chain) != 2 {
			continue
		}
		if chain[1].Equal(b.ca) {
			return nil
		}
	}
	return fmt.Errorf("%w：不是專案 CA 直接簽的", errPeer)
}

// Expiry 是這份憑據幾時不能用：葉憑證與 CA 較早的那個到期時刻（過了任何一張，LoadBundle 都不再收），
// 給到期提醒用（ADR-0006 決策 10，驗收 d-cert-expiry CE1）。
func (b *Bundle) Expiry() time.Time {
	if b.ca.NotAfter.Before(b.leaf.NotAfter) {
		return b.ca.NotAfter
	}
	return b.leaf.NotAfter
}
