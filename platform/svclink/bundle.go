package svclink

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"time"
)

// Role 是憑證的用途：遊戲出示伺服器憑證，GM、營運後台出示用戶端憑證（ADR-0006 決策 2）。
type Role uint8

// 兩種角色。零值不是任何一種，載入時拒絕。
const (
	RoleServer Role = iota + 1
	RoleClient
)

func (r Role) eku() x509.ExtKeyUsage {
	if r == RoleServer {
		return x509.ExtKeyUsageServerAuth
	}
	return x509.ExtKeyUsageClientAuth
}

func (r Role) String() string {
	switch r {
	case RoleServer:
		return "伺服器"
	case RoleClient:
		return "用戶端"
	}
	return fmt.Sprintf("Role(%d)", uint8(r))
}

// Bundle 是一個服務的憑據：自己的私鑰與葉憑證、專案 CA（恰好一張，既簽自己的葉憑證、也是唯一信的）。
// 建立後不再改，可以同時使用。換 CA 與撤銷一樣是整組重發、同一次部署全部換（ADR-0006 決策 10、D-2026-12-10-P-01）。
type Bundle struct {
	self  Identity
	role  Role
	cert  tls.Certificate
	leaf  *x509.Certificate
	ca    *x509.Certificate
	roots *x509.CertPool
}

// LoadBundle 讀一個服務的憑據（Parameter Store 的 /<專案>/svc_<名稱>，以檔案掛載進容器）：
// 一塊 PRIVATE KEY（PKCS#8、ECDSA P-256）、一張葉憑證、簽它的 CA，恰好這三塊，都不帶 PEM 標頭。
// 葉憑證要恰好一個 DNS SAN 而且等於 self、沒有 IP／URI／信箱 SAN、EKU 恰好是 role 那一個、不是 CA、在 now 時有效；
// CA 要 pathlen:0、簽了這張葉憑證、在 now 時有效。任何一條不合回 ErrConfig；有效期最後才看，其他都過、只是過期的另外也是 ErrExpired。
func LoadBundle(pemBytes []byte, self Identity, role Role, now time.Time) (*Bundle, error) {
	if _, err := ParseIdentity(string(self)); err != nil {
		return nil, err
	}
	if role != RoleServer && role != RoleClient {
		return nil, fmt.Errorf("%w：角色 %s", ErrConfig, role)
	}
	key, leaf, ca, err := splitPEM(pemBytes)
	if err != nil {
		return nil, err
	}
	if err = checkLeaf(leaf, self, role); err != nil {
		return nil, err
	}
	pub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok || !pub.Equal(key.Public()) {
		return nil, fmt.Errorf("%w：私鑰和葉憑證對不上", ErrConfig)
	}
	if err = checkCA(ca); err != nil {
		return nil, err
	}
	if leaf.CheckSignatureFrom(ca) != nil {
		return nil, fmt.Errorf("%w：包裡的 CA 沒有簽自己的葉憑證", ErrConfig)
	}
	if err = checkValidity(leaf, ca, now); err != nil {
		return nil, err
	}
	b := &Bundle{self: self, role: role, leaf: leaf, ca: ca, roots: x509.NewCertPool()}
	b.roots.AddCert(ca)
	b.cert = tls.Certificate{Certificate: [][]byte{leaf.Raw}, PrivateKey: key, Leaf: leaf}
	return b, nil
}

// splitPEM 把憑據包拆成私鑰、葉憑證與 CA。只收 PRIVATE KEY 與 CERTIFICATE 兩種區塊，各區塊都不帶標頭；
// 區塊之前、之間、之後都只能有空白。pem.Decode 會跳過區塊前的文字與壞掉的區塊，所以每一塊都要從目前位置的 BEGIN 開始、
// 解出來的那一段裡恰好一個 BEGIN。
func splitPEM(b []byte) (*ecdsa.PrivateKey, *x509.Certificate, *x509.Certificate, error) {
	var (
		key  *ecdsa.PrivateKey
		leaf *x509.Certificate
		ca   *x509.Certificate
	)
	begin := []byte("-----BEGIN ")
	for {
		b = bytes.TrimLeft(b, " \t\r\n")
		if len(b) == 0 {
			break
		}
		if !bytes.HasPrefix(b, begin) {
			return nil, nil, nil, fmt.Errorf("%w：PEM 區塊之外有別的內容", ErrConfig)
		}
		blk, rest := pem.Decode(b)
		if blk == nil || bytes.Count(b[:len(b)-len(rest)], begin) != 1 {
			return nil, nil, nil, fmt.Errorf("%w：有解不開的 PEM 區塊", ErrConfig)
		}
		b = rest
		if len(blk.Headers) > 0 {
			return nil, nil, nil, fmt.Errorf("%w：%s 區塊不收標頭", ErrConfig, blk.Type)
		}
		switch blk.Type {
		case "PRIVATE KEY":
			if key != nil {
				return nil, nil, nil, fmt.Errorf("%w：私鑰只能有一把", ErrConfig)
			}
			k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%w：私鑰解不開（要 PKCS#8）", ErrConfig)
			}
			ek, ok := k.(*ecdsa.PrivateKey)
			if !ok || ek.Curve != elliptic.P256() {
				return nil, nil, nil, fmt.Errorf("%w：私鑰要是 ECDSA P-256", ErrConfig)
			}
			key = ek
		case "CERTIFICATE":
			c, err := x509.ParseCertificate(blk.Bytes)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%w：憑證解不開：%w", ErrConfig, err)
			}
			if !c.IsCA {
				if leaf != nil {
					return nil, nil, nil, fmt.Errorf("%w：葉憑證只能有一張", ErrConfig)
				}
				leaf = c
				continue
			}
			if ca != nil {
				return nil, nil, nil, fmt.Errorf("%w：CA 憑證只能有一張（換 CA 是整組重發，不做新舊並信）", ErrConfig)
			}
			ca = c
		default:
			return nil, nil, nil, fmt.Errorf("%w：不收 %s 區塊", ErrConfig, blk.Type)
		}
	}
	if key == nil || leaf == nil || ca == nil {
		return nil, nil, nil, fmt.Errorf("%w：要有一把私鑰、一張葉憑證與一張 CA", ErrConfig)
	}
	return key, leaf, ca, nil
}

// checkLeaf 是葉憑證的形狀：載入自己的與握手時對方的都用這一條（ADR-0006 決策 2、10）。
// Go 把沒有 EKU 的憑證當成什麼用途都可以，所以 EKU 要明確比對，不交給標準驗證。
func checkLeaf(c *x509.Certificate, want Identity, role Role) error {
	switch {
	case c.IsCA || (c.BasicConstraintsValid && c.IsCA):
		return fmt.Errorf("%w：葉憑證不能是 CA", ErrConfig)
	case len(c.DNSNames) != 1 || c.DNSNames[0] != string(want):
		return fmt.Errorf("%w：葉憑證要恰好一個 DNS SAN「%s」，得 %q", ErrConfig, want, c.DNSNames)
	case len(c.IPAddresses) > 0 || len(c.URIs) > 0 || len(c.EmailAddresses) > 0:
		return fmt.Errorf("%w：葉憑證不能有 IP、URI 或信箱 SAN", ErrConfig)
	case len(c.ExtKeyUsage) != 1 || c.ExtKeyUsage[0] != role.eku() || len(c.UnknownExtKeyUsage) > 0:
		return fmt.Errorf("%w：%s憑證的 EKU 要恰好是 %v", ErrConfig, role, role.eku())
	case c.KeyUsage&x509.KeyUsageCertSign != 0:
		return fmt.Errorf("%w：葉憑證不能簽憑證", ErrConfig)
	}
	return nil
}

// checkCA：專案 CA 只簽葉憑證（pathlen:0），簽不出中繼 CA。
func checkCA(c *x509.Certificate) error {
	if !c.BasicConstraintsValid || !c.IsCA || c.MaxPathLen != 0 || !c.MaxPathLenZero || c.KeyUsage&x509.KeyUsageCertSign == 0 {
		return fmt.Errorf("%w：CA 憑證要 basicConstraints CA:TRUE、pathlen:0，並能簽憑證", ErrConfig)
	}
	return nil
}

// checkValidity 看葉憑證與 CA 的有效期。先看兩張都生效了，再看過期：ErrExpired 只留給「原本是好的、放到過期」的憑據。
func checkValidity(leaf, ca *x509.Certificate, now time.Time) error {
	if now.Before(leaf.NotBefore) || now.Before(ca.NotBefore) {
		return fmt.Errorf("%w：憑據還沒生效（葉憑證從 %s、CA 從 %s）", ErrConfig, leaf.NotBefore.Format(time.RFC3339), ca.NotBefore.Format(time.RFC3339))
	}
	if now.After(leaf.NotAfter) || now.After(ca.NotAfter) {
		return fmt.Errorf("%w：%w（葉憑證到 %s、CA 到 %s）", ErrConfig, ErrExpired, leaf.NotAfter.Format(time.RFC3339), ca.NotAfter.Format(time.RFC3339))
	}
	return nil
}
