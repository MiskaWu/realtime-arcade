package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"go.yaml.in/yaml/v3"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
)

// maxAccountsFile 是帳號設定檔的大小上限；一個帳號一百多位元組，64 KiB 綽綽有餘。
const maxAccountsFile = 64 << 10

var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type accountsFile struct {
	Accounts []accountEntry `yaml:"accounts"`
}

type accountEntry struct {
	ID        string    `yaml:"id"`
	Name      string    `yaml:"name"`
	Roles     []gm.Role `yaml:"roles"`
	KeySHA256 string    `yaml:"key_sha256"` // 金鑰的 SHA-256，64 個小寫十六進位；金鑰本身不進這個檔
	Disabled  bool      `yaml:"disabled"`
}

// ParseAccounts 讀正式帳號的設定檔（YAML，格式見 platform/gm/README.md 的「正式帳號」）。
// 不認得的欄位、雜湊不是 64 個小寫十六進位、沒有帳號、多份文件都拒絕。帳號格式、重複、角色組合由 api.New 檢查（規則只寫在那裡）。
func ParseAccounts(b []byte) ([]api.Account, error) {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var f accountsFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("帳號設定檔：%w：%w", ErrConfig, err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("帳號設定檔只能有一份文件：%w", ErrConfig)
	}
	if len(f.Accounts) == 0 {
		return nil, fmt.Errorf("帳號設定檔沒有帳號：%w", ErrConfig)
	}
	out := make([]api.Account, 0, len(f.Accounts))
	for _, e := range f.Accounts {
		if !hashPattern.MatchString(e.KeySHA256) {
			return nil, fmt.Errorf("帳號 %q 的 key_sha256 要是 64 個小寫十六進位：%w", e.ID, ErrConfig)
		}
		var sum [sha256.Size]byte
		if _, err := hex.Decode(sum[:], []byte(e.KeySHA256)); err != nil {
			return nil, fmt.Errorf("帳號 %q 的 key_sha256：%w：%w", e.ID, ErrConfig, err)
		}
		out = append(out, api.Account{ID: gm.OperatorID(e.ID), Name: e.Name, Roles: e.Roles, KeySHA256: sum, Disabled: e.Disabled})
	}
	return out, nil
}

// readAccounts 讀 MR_GM_ACCOUNTS 指的檔；沒設就沒有正式帳號。
func readAccounts(path string) ([]api.Account, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("讀帳號設定檔：%w", err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxAccountsFile+1))
	if err != nil {
		return nil, fmt.Errorf("讀帳號設定檔：%w", err)
	}
	if len(b) > maxAccountsFile {
		return nil, fmt.Errorf("帳號設定檔超過 %d 位元組：%w", maxAccountsFile, ErrConfig)
	}
	return ParseAccounts(b)
}
