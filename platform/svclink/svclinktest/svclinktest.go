// Package svclinktest 給用 svclink 的遊戲與平台模組寫測試：建一把測試用的專案 CA，發伺服器或用戶端的憑據。
// 憑證的形狀和 scripts/svc-certs.sh 產出的一樣（恰好一個 DNS SAN、EKU 依角色、CA 是 pathlen:0）。只給測試用。
package svclinktest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// t0 是測試用的固定時刻；憑證從它前一小時起有效，CA 90 天、葉憑證 30 天。
var t0 = time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

// Now 是測試用的固定時鐘。svclink.ServerConfig 與 ClientConfig 的 Now 帶這個。
func Now() time.Time { return t0 }

// CA 是測試用的專案 CA。
type CA struct {
	key  *ecdsa.PrivateKey
	cert *x509.Certificate
}

// NewCA 建一把新的 CA。不同的 CA 互不信任：拿來測「別的 CA 簽的同名憑證」。
func NewCA(tb testing.TB) *CA {
	tb.Helper()
	k := newKey(tb)
	tmpl := &x509.Certificate{
		SerialNumber: serial(tb), Subject: pkix.Name{CommonName: "svclinktest CA"},
		NotBefore: t0.Add(-time.Hour), NotAfter: t0.Add(90 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, MaxPathLen: 0, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		tb.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		tb.Fatal(err)
	}
	return &CA{key: k, cert: c}
}

// Bundle 發一份 id 的憑據（私鑰、葉憑證、這把 CA），用 svclink.LoadBundle 載入。
func (ca *CA) Bundle(tb testing.TB, id svclink.Identity, role svclink.Role) *svclink.Bundle {
	tb.Helper()
	b, err := svclink.LoadBundle(ca.PEM(tb, id, role), id, role, Now())
	if err != nil {
		tb.Fatalf("載入 %s 的憑據：%v", id, err)
	}
	return b
}

// PEM 發一份 id 的憑據，回傳 PEM（私鑰、葉憑證、CA），和腳本寫進秘密參數的內容同一種格式。
func (ca *CA) PEM(tb testing.TB, id svclink.Identity, role svclink.Role) []byte {
	tb.Helper()
	eku := x509.ExtKeyUsageServerAuth
	if role == svclink.RoleClient {
		eku = x509.ExtKeyUsageClientAuth
	}
	k := newKey(tb)
	tmpl := &x509.Certificate{
		SerialNumber: serial(tb), Subject: pkix.Name{CommonName: string(id)},
		NotBefore: t0.Add(-time.Hour), NotAfter: t0.Add(30 * 24 * time.Hour),
		DNSNames: []string{string(id)}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{eku}, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &k.PublicKey, ca.key)
	if err != nil {
		tb.Fatal(err)
	}
	kd, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		tb.Fatal(err)
	}
	out := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd})
	out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	return append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.cert.Raw})...)
}

func newKey(tb testing.TB) *ecdsa.PrivateKey {
	tb.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		tb.Fatal(err)
	}
	return k
}

func serial(tb testing.TB) *big.Int {
	tb.Helper()
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		tb.Fatal(err)
	}
	return n
}
