package svclink

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/url"
	"testing"
	"time"
)

// 測試用的固定時刻：憑證的有效期以它為準。
var t0 = time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

func fixedNow() time.Time { return t0 }

const (
	project    = "arcade-next"
	gameID     = Identity("baccarat.arcade-next.internal")
	otherGame  = Identity("slots.arcade-next.internal")
	backoffice = Identity("backoffice.arcade-next.internal")
	gm         = Identity("gm.arcade-next.internal")
	internalID = Identity("internal.arcade-next.internal")
)

// testCA 是測試用的專案 CA（pathlen:0）。
type testCA struct {
	key  *ecdsa.PrivateKey
	cert *x509.Certificate
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func serial(t *testing.T) *big.Int {
	t.Helper()
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func newCA(t *testing.T, mutate ...func(*x509.Certificate)) *testCA {
	t.Helper()
	k := newKey(t)
	tmpl := &x509.Certificate{
		SerialNumber: serial(t), Subject: pkix.Name{CommonName: project + " svclink CA"},
		NotBefore: t0.Add(-time.Hour), NotAfter: t0.Add(90 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, MaxPathLen: 0, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	for _, m := range mutate {
		m(tmpl)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &testCA{key: k, cert: c}
}

// leafTemplate 是腳本產出的形狀：恰好一個 DNS SAN、EKU 依角色、CN 也寫身分。
func leafTemplate(t *testing.T, id Identity, role Role) *x509.Certificate {
	t.Helper()
	return &x509.Certificate{
		SerialNumber: serial(t), Subject: pkix.Name{CommonName: string(id)},
		NotBefore: t0.Add(-time.Hour), NotAfter: t0.Add(90 * 24 * time.Hour),
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{role.eku()}, DNSNames: []string{string(id)},
	}
}

// issue 用這個 CA 簽一張葉憑證，回傳私鑰與憑證的 PEM。mutate 改模板，用來做各種不合規則的憑證。
func (ca *testCA) issue(t *testing.T, id Identity, role Role, mutate ...func(*x509.Certificate)) (keyPEM, certPEM []byte) {
	t.Helper()
	k := newKey(t)
	tmpl := leafTemplate(t, id, role)
	for _, m := range mutate {
		m(tmpl)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &k.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return keyPEMOf(t, k), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func keyPEMOf(t *testing.T, k *ecdsa.PrivateKey) []byte {
	t.Helper()
	b, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: b})
}

func (ca *testCA) pem() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.cert.Raw})
}

// withHeader 把一塊 PEM 加上一個標頭（RFC 1421 的 Key: Value），給「憑據包不收任何標頭」的反例用。
func withHeader(t *testing.T, block []byte, k, v string) []byte {
	t.Helper()
	b, rest := pem.Decode(block)
	if b == nil || len(rest) != 0 {
		t.Fatal("withHeader 要一塊 PEM")
	}
	b.Headers = map[string]string{k: v}
	return pem.EncodeToMemory(b)
}

func join(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// bundleFor 是一份合規則的憑據包：私鑰、葉憑證、這個 CA。
func (ca *testCA) bundleFor(t *testing.T, id Identity, role Role) *Bundle {
	t.Helper()
	k, c := ca.issue(t, id, role)
	b, err := LoadBundle(join(k, c, ca.pem()), id, role, t0)
	if err != nil {
		t.Fatalf("載入 %s 的憑據：%v", id, err)
	}
	return b
}

// 改模板的小工具，給各種不合規則的憑證用。
func withDNS(names ...string) func(*x509.Certificate) {
	return func(c *x509.Certificate) { c.DNSNames = names }
}

func withEKU(eku ...x509.ExtKeyUsage) func(*x509.Certificate) {
	return func(c *x509.Certificate) { c.ExtKeyUsage = eku }
}

func withIP(ip string) func(*x509.Certificate) {
	return func(c *x509.Certificate) { c.IPAddresses = []net.IP{net.ParseIP(ip)} }
}

func withURI(raw string) func(*x509.Certificate) {
	return func(c *x509.Certificate) {
		u, _ := url.Parse(raw)
		c.URIs = []*url.URL{u}
	}
}

func withEmail(e string) func(*x509.Certificate) {
	return func(c *x509.Certificate) { c.EmailAddresses = []string{e} }
}

func withCN(cn string) func(*x509.Certificate) {
	return func(c *x509.Certificate) { c.Subject.CommonName = cn }
}

func expiredAt(end time.Time) func(*x509.Certificate) {
	return func(c *x509.Certificate) { c.NotBefore, c.NotAfter = end.Add(-48*time.Hour), end }
}

func asCA() func(*x509.Certificate) {
	return func(c *x509.Certificate) {
		c.IsCA, c.MaxPathLen, c.MaxPathLenZero = true, 0, true
		c.KeyUsage |= x509.KeyUsageCertSign
	}
}

// tlsCert 用這個 CA 簽一張葉憑證，直接組成 tls.Certificate（給自己組 TLS 設定的「不合規則的呼叫端」用）。
func (ca *testCA) tlsCert(t *testing.T, id Identity, role Role, mutate ...func(*x509.Certificate)) tls.Certificate {
	t.Helper()
	k, c := ca.issue(t, id, role, mutate...)
	return pair(t, k, c)
}
