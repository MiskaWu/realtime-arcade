package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// tree 在暫存目錄裡照部署包的版面建一棵樹：quadlet/ 底下兩個單元、根目錄的 site.caddy 與可執行的 backup.sh。
func tree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "quadlet", "p-db.container"), "[Container]\nImage=x\n", 0o644)
	mustWrite(t, filepath.Join(dir, "quadlet", "p.network"), "[Network]\nInternal=true\n", 0o644)
	mustWrite(t, filepath.Join(dir, "site.caddy"), "p.example.com {\n}\n", 0o644)
	mustWrite(t, filepath.Join(dir, "backup.sh"), "#!/bin/sh\n", 0o755)
	return dir
}

func mustWrite(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil { // 不受 umask 影響
		t.Fatal(err)
	}
}

func mustArchive(t *testing.T, dir string) []byte {
	t.Helper()
	b, err := archive(dir)
	if err != nil {
		t.Fatalf("archive(%s)：%v", dir, err)
	}
	return b
}

// 驗收 BW4：同一棵內容在不同的建立順序、檔案時間、權限位元（同樣有沒有執行位元）下，封裝檔逐位元組相同。
func TestArchiveReproducible(t *testing.T) {
	a := mustArchive(t, tree(t))

	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "backup.sh"), "#!/bin/sh\n", 0o700)
	mustWrite(t, filepath.Join(dir, "site.caddy"), "p.example.com {\n}\n", 0o600)
	mustWrite(t, filepath.Join(dir, "quadlet", "p.network"), "[Network]\nInternal=true\n", 0o664)
	mustWrite(t, filepath.Join(dir, "quadlet", "p-db.container"), "[Container]\nImage=x\n", 0o640)
	if err := os.Chmod(filepath.Join(dir, "quadlet"), 0o700); err != nil { //nolint:gosec // 測試要的就是不同的權限位元
		t.Fatal(err)
	}
	old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	for _, p := range []string{"backup.sh", "site.caddy", "quadlet", "quadlet/p.network", "quadlet/p-db.container"} {
		if err := os.Chtimes(filepath.Join(dir, p), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if b := mustArchive(t, dir); !bytes.Equal(a, b) {
		t.Fatalf("同樣的內容打出不同的封裝檔（%d 與 %d 位元組）", len(a), len(b))
	}
}

// 驗收 BW4：gzip 標頭不寫時間、檔名與作業系統；tar 的每個成員時間 0、擁有者 0、權限只有 644 與 755，照路徑排序。
func TestArchiveHeaders(t *testing.T) {
	b := mustArchive(t, tree(t))
	if len(b) < 10 || b[0] != 0x1f || b[1] != 0x8b || b[2] != 8 {
		t.Fatalf("不是 gzip：% x", b[:min(len(b), 10)])
	}
	if b[3] != 0 {
		t.Errorf("gzip 的旗標要是 0（沒有檔名、註解、額外欄位），現在是 %#x", b[3])
	}
	if !bytes.Equal(b[4:8], []byte{0, 0, 0, 0}) {
		t.Errorf("gzip 標頭的時間要是 0，現在是 % x", b[4:8])
	}
	if b[9] != 255 {
		t.Errorf("gzip 標頭的作業系統要是 255（不知道），現在是 %d", b[9])
	}

	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(zr)
	var names []string
	want := map[string]int64{"backup.sh": 0o755, "quadlet/": 0o755, "quadlet/p-db.container": 0o644, "quadlet/p.network": 0o644, "site.caddy": 0o644}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
		if h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" {
			t.Errorf("%s：擁有者要是 0、名稱空白，現在是 %d/%d %q/%q", h.Name, h.Uid, h.Gid, h.Uname, h.Gname)
		}
		if !h.ModTime.Equal(time.Unix(0, 0)) {
			t.Errorf("%s：時間要是 0，現在是 %v", h.Name, h.ModTime)
		}
		if h.Format != tar.FormatUSTAR {
			t.Errorf("%s：格式要是 USTAR，現在是 %v", h.Name, h.Format)
		}
		if m, ok := want[h.Name]; !ok || h.Mode != m {
			t.Errorf("%s：權限 %o，要 %o", h.Name, h.Mode, m)
		}
		wantType := byte(tar.TypeReg)
		if strings.HasSuffix(h.Name, "/") {
			wantType = tar.TypeDir
		}
		if h.Typeflag != wantType {
			t.Errorf("%s：種類 %q，要 %q", h.Name, h.Typeflag, wantType)
		}
	}
	got := strings.Join(names, " ")
	if got != "backup.sh quadlet/ quadlet/p-db.container quadlet/p.network site.caddy" {
		t.Errorf("成員順序：%s", got)
	}
}

// 驗收 BW4：來源只收一般檔與資料夾，名稱只收安全的字元、不收隱藏檔。
func TestArchiveRefuses(t *testing.T) {
	cases := map[string]struct {
		mutate func(t *testing.T, dir string)
		want   error
	}{
		"符號連結": {func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Symlink("backup.sh", filepath.Join(dir, "quadlet", "p-x.container")); err != nil {
				t.Fatal(err)
			}
		}, errFileType},
		"硬連結": {func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Link(filepath.Join(dir, "site.caddy"), filepath.Join(dir, "quadlet", "p-x.container")); err != nil {
				t.Fatal(err)
			}
		}, errHardLink},
		"隱藏檔": {func(t *testing.T, dir string) {
			t.Helper()
			mustWrite(t, filepath.Join(dir, "quadlet", "._p-db.container"), "x", 0o644)
		}, errBadName},
		"名稱有空白": {func(t *testing.T, dir string) {
			t.Helper()
			mustWrite(t, filepath.Join(dir, "quadlet", "p x.container"), "x", 0o644)
		}, errBadName},
		"具名管道": {func(t *testing.T, dir string) {
			t.Helper()
			if err := syscall.Mkfifo(filepath.Join(dir, "quadlet", "p-x.container"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, errFileType},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := tree(t)
			c.mutate(t, dir)
			if _, err := archive(dir); !errors.Is(err, c.want) {
				t.Fatalf("%s 要以「%v」拒收，結果是 %v", name, c.want, err)
			}
		})
	}
}

// 驗收 BW5：比對的對象是封裝檔的位元組。只比解開後的內容看不到的差異（權限、符號連結、硬連結、重複的成員、.. 路徑）
// 與多一個、少一個檔、改一個位元組，都要擋。變體用同一支寫法產生，只差那一項。
func TestCheckVariants(t *testing.T) {
	dir := tree(t)
	good := mustArchive(t, dir)
	if err := check(good, dir); err != nil {
		t.Fatalf("照這棵樹打的封裝檔要通過：%v", err)
	}
	base, err := collect(dir)
	if err != nil {
		t.Fatal(err)
	}
	find := func(ms []member, name string) int {
		for i, m := range ms {
			if m.hdr.Name == name {
				return i
			}
		}
		t.Fatalf("沒有成員 %s", name)
		return -1
	}
	variants := map[string]func([]member) []member{
		"多一個檔": func(ms []member) []member {
			return append(ms, regular("quadlet/p-x.container", 0o644, "[Container]\n"))
		},
		"少一個檔": func(ms []member) []member {
			i := find(ms, "quadlet/p.network")
			return append(ms[:i:i], ms[i+1:]...)
		},
		"改一個位元組": func(ms []member) []member {
			i := find(ms, "site.caddy")
			d := bytes.Clone(ms[i].data)
			d[0] ^= 1
			ms[i] = regular(ms[i].hdr.Name, ms[i].hdr.Mode, string(d))
			return ms
		},
		"改權限": func(ms []member) []member {
			i := find(ms, "site.caddy")
			ms[i] = regular(ms[i].hdr.Name, 0o755, string(ms[i].data))
			return ms
		},
		"符號連結": func(ms []member) []member {
			i := find(ms, "site.caddy")
			h := header(ms[i].hdr.Name, 0o644)
			h.Typeflag, h.Linkname = tar.TypeSymlink, "/etc/passwd"
			ms[i] = member{hdr: h}
			return ms
		},
		"硬連結": func(ms []member) []member {
			i := find(ms, "quadlet/p.network")
			h := header(ms[i].hdr.Name, 0o644)
			h.Typeflag, h.Linkname = tar.TypeLink, "quadlet/p-db.container"
			ms[i] = member{hdr: h}
			return ms
		},
		"重複的成員": func(ms []member) []member { // 第二份內容一樣：解開後看不出來
			i := find(ms, "site.caddy")
			return append(ms, regular(ms[i].hdr.Name, ms[i].hdr.Mode, string(ms[i].data)))
		},
		".. 路徑": func(ms []member) []member { // 解開後落在同一個地方
			i := find(ms, "site.caddy")
			ms[i] = regular("quadlet/../site.caddy", ms[i].hdr.Mode, string(ms[i].data))
			return ms
		},
	}
	for name, mutate := range variants {
		t.Run(name, func(t *testing.T) {
			ms := make([]member, len(base))
			copy(ms, base)
			b, err := encode(mutate(ms))
			if err != nil {
				t.Fatal(err)
			}
			if err := check(b, dir); !errors.Is(err, errMismatch) {
				t.Fatalf("%s 的封裝檔要以「%v」擋下，結果是 %v", name, errMismatch, err)
			}
		})
	}
}

// 驗收 BW4：寫封裝檔不覆寫已經存在的檔。
func TestWriteRefusesExisting(t *testing.T) {
	dir := tree(t)
	out := filepath.Join(t.TempDir(), "bundle.tar.gz")
	if err := run([]string{"write", dir, out}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"write", dir, out}); err == nil {
		t.Fatal("輸出已經存在時要失敗")
	}
	if err := run([]string{"check", out, dir}); err != nil {
		t.Fatalf("剛寫的封裝檔要通過比對：%v", err)
	}
	for _, args := range [][]string{{"bogus"}, {"bogus", dir, out}, {"check", out}} {
		if err := run(args); !errors.Is(err, errUsage) {
			t.Fatalf("用法 %q 要以「%v」失敗，結果是 %v", args, errUsage, err)
		}
	}
}
