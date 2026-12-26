package svclink

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"
)

// 驗收 SL1：只收 <名稱>.<專案>.internal。
func TestParseIdentity(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"baccarat.arcade-next.internal", "gm.arcade.internal", "a.b.internal", strings.Repeat("a", 40) + ".b.internal", "memory-rush.arcade-next.internal"} {
		if id, err := ParseIdentity(ok); err != nil || string(id) != ok {
			t.Errorf("%q 應該收：%v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "baccarat", "baccarat.internal", "baccarat.arcade-next.internal.", "Baccarat.arcade-next.internal",
		"-baccarat.arcade-next.internal", "baccarat-.arcade-next.internal", "baccarat.arcade-next.local",
		strings.Repeat("a", 41) + ".b.internal", "a.b.c.internal", "a_b.c.internal", "*.arcade-next.internal",
		"baccarat.arcade-next.internal\n", " baccarat.arcade-next.internal",
	} {
		if _, err := ParseIdentity(bad); !errors.Is(err, ErrConfig) {
			t.Errorf("%q 應該回 ErrConfig，得 %v", bad, err)
		}
	}
}

// 驗收 d-cert-expiry CE1：到期時刻取葉憑證與 CA 較早的那個。過了任何一張的期限 LoadBundle 都不再收，
// 到期提醒（營運後台的健康回應）要報的是「這份憑據幾時不能用」，不是只看葉憑證。
func TestBundleExpiryIsEarlierOfLeafAndCA(t *testing.T) {
	t.Parallel()
	day := 24 * time.Hour
	caEnd := t0.Add(10 * day)
	early := newCA(t, func(c *x509.Certificate) { c.NotAfter = caEnd })
	key, cert := early.issue(t, gameID, RoleServer) // 葉憑證照模板 90 天，比 CA 晚到期
	b, err := LoadBundle(join(key, cert, early.pem()), gameID, RoleServer, t0)
	if err != nil {
		t.Fatalf("CA 比葉憑證早到期的包應該收：%v", err)
	}
	if !b.Expiry().Equal(caEnd) {
		t.Errorf("CA 比葉憑證早到期時，到期時刻要是 CA 的 %v，得 %v", caEnd, b.Expiry())
	}

	leafEnd := t0.Add(20 * day)
	ca := newCA(t) // CA 照模板 90 天
	key, cert = ca.issue(t, gameID, RoleServer, func(c *x509.Certificate) { c.NotAfter = leafEnd })
	if b, err = LoadBundle(join(key, cert, ca.pem()), gameID, RoleServer, t0); err != nil {
		t.Fatalf("葉憑證比 CA 早到期的包應該收：%v", err)
	}
	if !b.Expiry().Equal(leafEnd) {
		t.Errorf("葉憑證比 CA 早到期時，到期時刻要是葉憑證的 %v，得 %v", leafEnd, b.Expiry())
	}
}

// 驗收 SL2：憑據包的形狀，逐條一個被拒的例子。
func TestLoadBundle(t *testing.T) {
	t.Parallel()
	ca, old, stranger := newCA(t), newCA(t), newCA(t)
	key, cert := ca.issue(t, gameID, RoleServer)

	good := join(key, cert, ca.pem())
	b, err := LoadBundle(good, gameID, RoleServer, t0)
	if err != nil {
		t.Fatalf("合規則的包被拒：%v", err)
	}
	if !b.Expiry().Equal(t0.Add(90 * 24 * time.Hour)) {
		t.Fatalf("到期時刻：%v", b.Expiry())
	}
	if _, err = LoadBundle(join(ca.pem(), cert, key), gameID, RoleServer, t0); err != nil {
		t.Fatalf("區塊順序不同的包被拒：%v", err)
	}

	otherKey := keyPEMOf(t, newKey(t))
	mustLeaf := func(mutate ...func(*x509.Certificate)) []byte {
		k, c := ca.issue(t, gameID, RoleServer, mutate...)
		return join(k, c, ca.pem())
	}
	cases := []struct {
		name string
		pem  []byte
		id   Identity
		role Role
	}{
		{"空的", nil, gameID, RoleServer},
		{"沒有私鑰", join(cert, ca.pem()), gameID, RoleServer},
		{"沒有葉憑證", join(key, ca.pem()), gameID, RoleServer},
		{"沒有 CA", join(key, cert), gameID, RoleServer},
		{"兩把私鑰", join(key, key, cert, ca.pem()), gameID, RoleServer},
		{"兩張葉憑證", join(key, cert, cert, ca.pem()), gameID, RoleServer},
		{"私鑰和葉憑證對不上", join(otherKey, cert, ca.pem()), gameID, RoleServer},
		{"簽葉憑證的 CA 不在包裡", join(key, cert, stranger.pem()), gameID, RoleServer},
		{"身分不同", good, otherGame, RoleServer},
		{"角色不同", good, gameID, RoleClient},
		{"零值角色", good, gameID, 0},
		{"身分寫法不對", good, "baccarat", RoleServer},
		{"沒有 SAN", mustLeaf(withDNS()), gameID, RoleServer},
		{"兩個 DNS SAN", mustLeaf(withDNS(string(gameID), string(otherGame))), gameID, RoleServer},
		{"CN 對但 SAN 不對", mustLeaf(withDNS(string(otherGame)), withCN(string(gameID))), gameID, RoleServer},
		{"帶 IP SAN", mustLeaf(withIP("10.0.0.1")), gameID, RoleServer},
		{"帶 URI SAN", mustLeaf(withURI("spiffe://arcade-next/baccarat")), gameID, RoleServer},
		{"帶信箱 SAN", mustLeaf(withEmail("x@example.com")), gameID, RoleServer},
		{"沒有 EKU", mustLeaf(withEKU()), gameID, RoleServer},
		{"EKU 是用戶端", mustLeaf(withEKU(x509.ExtKeyUsageClientAuth)), gameID, RoleServer},
		{"EKU 兩種都帶", mustLeaf(withEKU(x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth)), gameID, RoleServer},
		{"EKU 是任意用途", mustLeaf(withEKU(x509.ExtKeyUsageAny)), gameID, RoleServer},
		{"過期", mustLeaf(expiredAt(t0.Add(-time.Minute))), gameID, RoleServer},
		{"還沒生效", mustLeaf(func(c *x509.Certificate) { c.NotBefore = t0.Add(time.Hour) }), gameID, RoleServer},
		{"葉憑證是 CA", mustLeaf(asCA()), gameID, RoleServer},
		{"CA 沒有 pathlen:0", func() []byte {
			loose := newCA(t, func(c *x509.Certificate) { c.MaxPathLen, c.MaxPathLenZero = -1, false })
			k, c := loose.issue(t, gameID, RoleServer)
			return join(k, c, loose.pem())
		}(), gameID, RoleServer},
		// 恰好一張 CA，任何區塊都不帶標頭（D-2026-12-10-P-01：不做新舊並信的過渡）。
		{"兩張 CA", join(key, cert, ca.pem(), old.pem()), gameID, RoleServer},
		{"兩張 CA，簽它的那張在後面", join(key, cert, old.pem(), ca.pem()), gameID, RoleServer},
		{"兩張 CA，另一張帶截止標頭", join(key, cert, ca.pem(), withHeader(t, old.pem(), "Svclink-Previous-Until", t0.Add(time.Hour).Format(time.RFC3339))), gameID, RoleServer},
		{"CA 三張", join(key, cert, ca.pem(), old.pem(), stranger.pem()), gameID, RoleServer},
		{"CA 帶標頭", join(key, cert, withHeader(t, ca.pem(), "X", "y")), gameID, RoleServer},
		{"葉憑證帶標頭", join(key, withHeader(t, cert, "X", "y"), ca.pem()), gameID, RoleServer},
		{"私鑰帶標頭", join(withHeader(t, key, "Proc-Type", "4,ENCRYPTED"), cert, ca.pem()), gameID, RoleServer},
		{"不收的區塊種類", join(key, cert, ca.pem(), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: []byte{1}})), gameID, RoleServer},
		{"區塊外有別的內容", join(key, cert, ca.pem(), []byte("garbage")), gameID, RoleServer},
		{"區塊之前有別的內容", join([]byte("garbage\n"), key, cert, ca.pem()), gameID, RoleServer},
		{"區塊之間有別的內容", join(key, []byte("garbage\n"), cert, ca.pem()), gameID, RoleServer},
		{"壞掉的區塊夾在中間", join(key, []byte("-----BEGIN CERTIFICATE-----\n!!!\n-----END CERTIFICATE-----\n"), cert, ca.pem()), gameID, RoleServer},
		{"CA 過期", func() []byte {
			expired := newCA(t, func(c *x509.Certificate) { c.NotAfter = t0.Add(-time.Minute) })
			k, c := expired.issue(t, gameID, RoleServer)
			return join(k, c, expired.pem())
		}(), gameID, RoleServer},
		{"CA 還沒生效", func() []byte {
			early := newCA(t, func(c *x509.Certificate) { c.NotBefore = t0.Add(time.Hour) })
			k, c := early.issue(t, gameID, RoleServer)
			return join(k, c, early.pem())
		}(), gameID, RoleServer},
	}
	for _, c := range cases {
		if _, err := LoadBundle(c.pem, c.id, c.role, t0); !errors.Is(err, ErrConfig) {
			t.Errorf("%s：應該回 ErrConfig，得 %v", c.name, err)
		}
	}
}

// 過期的錯誤寫得出葉憑證與 CA 各到哪一天：遊戲把它原樣記進日誌，看日誌就知道是哪一天過期、要不要連 CA 一起換。
// 憑據的內容一行都不帶出來。
func TestLoadBundleExpiredNamesTheDates(t *testing.T) {
	t.Parallel()
	leafEnd, caEnd := t0.Add(-26*time.Hour), t0.Add(-time.Hour)
	ca := newCA(t, expiredAt(caEnd))
	key, cert := ca.issue(t, gameID, RoleServer, expiredAt(leafEnd))
	bundle := join(key, cert, ca.pem())
	_, err := LoadBundle(bundle, gameID, RoleServer, t0)
	if !errors.Is(err, ErrExpired) {
		t.Fatalf("應該認得出是過期，得 %v", err)
	}
	for _, want := range []string{"葉憑證到 " + leafEnd.Format(time.RFC3339), "CA 到 " + caEnd.Format(time.RFC3339)} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("錯誤訊息沒寫「%s」：%v", want, err)
		}
	}
	for line := range strings.Lines(string(bundle)) {
		if line = strings.TrimSpace(line); line != "" && strings.Contains(err.Error(), line) {
			t.Fatal("錯誤訊息帶出憑據的內容")
		}
	}
}

// 載入的錯誤訊息不能帶出私鑰（日誌會記下載入失敗的原因）。
func TestLoadBundleErrorHidesKey(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	key, cert := ca.issue(t, gameID, RoleServer)
	_, err := LoadBundle(join(key, cert, ca.pem()), otherGame, RoleServer, t0)
	if err == nil {
		t.Fatal("身分不同應該被拒")
	}
	blk, _ := pem.Decode(key)
	if strings.Contains(err.Error(), "PRIVATE") || strings.Contains(err.Error(), string(blk.Bytes)) {
		t.Fatalf("錯誤訊息帶出私鑰：%v", err)
	}
}

// 驗收 SL17：其他檢查都過、只是過了有效期，才認得出是過期（ErrExpired，同時仍是 ErrConfig）。
// 過期又有別處不對、還沒生效，都不算：呼叫端拿 ErrExpired 當「可以少開監聽、照常啟動」，多認一種就會把設錯的憑據也放過去。
func TestLoadBundleExpired(t *testing.T) {
	t.Parallel()
	past := t0.Add(-time.Minute)
	gone, early := expiredAt(past), func(c *x509.Certificate) { c.NotBefore = t0.Add(time.Hour) }
	ca, goneCA, earlyCA, stranger := newCA(t), newCA(t, gone), newCA(t, early), newCA(t)
	loose := newCA(t, func(c *x509.Certificate) { c.MaxPathLen, c.MaxPathLenZero = -1, false })
	pack := func(ca *testCA, mutate ...func(*x509.Certificate)) []byte {
		k, c := ca.issue(t, gameID, RoleServer, mutate...)
		return join(k, c, ca.pem())
	}
	key, cert := ca.issue(t, gameID, RoleServer, gone)
	for _, c := range []struct {
		name    string
		pem     []byte
		id      Identity
		role    Role
		expired bool
	}{
		{"葉憑證過期", pack(ca, gone), gameID, RoleServer, true},
		{"CA 過期", pack(goneCA), gameID, RoleServer, true},
		{"葉憑證與 CA 都過期", pack(goneCA, gone), gameID, RoleServer, true},
		{"葉憑證還沒生效", pack(ca, early), gameID, RoleServer, false},
		{"CA 還沒生效", pack(earlyCA), gameID, RoleServer, false},
		{"葉憑證過期，CA 還沒生效", pack(earlyCA, gone), gameID, RoleServer, false},
		{"CA 過期，葉憑證還沒生效", pack(goneCA, early), gameID, RoleServer, false},
		{"過期，身分不同", pack(ca, gone), otherGame, RoleServer, false},
		{"過期，角色不同", pack(ca, gone), gameID, RoleClient, false},
		{"過期，兩個 DNS SAN", pack(ca, gone, withDNS(string(gameID), string(otherGame))), gameID, RoleServer, false},
		{"過期，私鑰對不上", join(keyPEMOf(t, newKey(t)), cert, ca.pem()), gameID, RoleServer, false},
		{"過期，CA 沒簽它", join(key, cert, stranger.pem()), gameID, RoleServer, false},
		{"過期，CA 沒有 pathlen:0", pack(loose, gone), gameID, RoleServer, false},
		{"過期，檔案後面有雜訊", join(key, cert, ca.pem(), []byte("garbage")), gameID, RoleServer, false},
		{"過期，沒有 CA", join(key, cert), gameID, RoleServer, false},
	} {
		b, err := LoadBundle(c.pem, c.id, c.role, t0)
		if b != nil || !errors.Is(err, ErrConfig) {
			t.Errorf("%s：應該回 ErrConfig、不回憑據，得 %v", c.name, err)
		}
		if got := errors.Is(err, ErrExpired); got != c.expired {
			t.Errorf("%s：ErrExpired 應為 %v，得 %v（%v）", c.name, c.expired, got, err)
		}
	}
}
