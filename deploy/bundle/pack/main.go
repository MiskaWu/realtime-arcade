// Command pack 寫部署包的封裝檔，以及拿重新產生的目錄和封裝檔逐位元組比對（ADR-0006 決策 4，驗收 b-bundle-whole-tree BW4、BW5）。
//
//	pack write <目錄> <封裝檔>   把目錄打成可重現的 tar.gz（封裝檔不能已經存在）
//	pack check <封裝檔> <目錄>   把目錄照同樣的寫法打一次，和封裝檔逐位元組比；不同就失敗，並列出哪些成員不同
//
// 可重現：成員照路徑排序（資料夾在自己的內容之前）、USTAR 格式、時間 0、擁有者 0 且不寫名稱、權限只有 644 與 755
// （來源有任何執行位元就是 755，資料夾都是 755）；gzip 標頭不寫時間與檔名，作業系統欄是 255（不知道）。
// 系統的 tar 各家寫出的位元組不同，所以封裝與比對都用這一支，只靠 Go 標準庫，版本跟著 go.mod。
// 來源只收一般檔與資料夾：符號連結、硬連結（連結數大於 1）、隱藏檔、名稱有安全字元以外的字與其他種類都拒收。
// 比對只看位元組：解開後才比內容的話，權限、符號連結、硬連結、重複的成員與 .. 路徑都看不到。
// 讀寫的路徑都是呼叫端（deploy/bundle/build.sh、check.sh）給的部署包目錄與封裝檔，讀它們是這支工具的用途。
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

const maxArchive = 32 << 20 // 比對時讀進來的封裝檔上限；部署包實際約 0.5 MB

// 哨兵錯誤：測試用 errors.Is 分辨；訊息另外附上是哪個成員。
var (
	errBadName  = errors.New("名稱只收英數與 _ @ . -、不以 . 開頭（不收隱藏檔）")
	errHardLink = errors.New("不收硬連結")
	errFileType = errors.New("只收一般檔與資料夾")
	errMismatch = errors.New("封裝檔和用這組參數重新產生的不同")
	errTooLarge = errors.New("封裝檔太大")
	errUsage    = errors.New("用法：pack write <目錄> <封裝檔>、pack check <封裝檔> <目錄>")
)

var nameRE = regexp.MustCompile(`^[A-Za-z0-9_@-][A-Za-z0-9_@.-]*$`) // 一段路徑：不以 . 開頭（隱藏檔、.、..）

// member 是封裝檔裡的一個成員。
type member struct {
	hdr  *tar.Header
	data []byte
}

func header(name string, mode int64) *tar.Header {
	return &tar.Header{
		Name:     name,
		Mode:     mode,
		ModTime:  time.Unix(0, 0),
		Typeflag: tar.TypeReg,
		Format:   tar.FormatUSTAR,
	}
}

func regular(name string, mode int64, data string) member {
	h := header(name, mode)
	h.Size = int64(len(data))
	return member{hdr: h, data: []byte(data)}
}

// entry 把走訪到的一個路徑變成成員；碰到不收的種類或名稱就失敗。
func entry(dir, path string) (member, error) {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return member{}, fmt.Errorf("%s 的相對路徑：%w", path, err)
	}
	rel = filepath.ToSlash(rel)
	for _, part := range strings.Split(rel, "/") {
		if !nameRE.MatchString(part) {
			return member{}, fmt.Errorf("%s：%w", rel, errBadName)
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return member{}, fmt.Errorf("讀 %s 的種類：%w", rel, err)
	}
	switch {
	case info.Mode().IsDir():
		h := header(rel+"/", 0o755)
		h.Typeflag = tar.TypeDir
		return member{hdr: h}, nil
	case info.Mode().IsRegular():
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 {
			return member{}, fmt.Errorf("%s：%w（連結數 %d）", rel, errHardLink, st.Nlink)
		}
		data, err := os.ReadFile(path) //nolint:gosec // 讀呼叫端給的部署包目錄底下的一般檔是這支工具的用途
		if err != nil {
			return member{}, fmt.Errorf("讀 %s：%w", rel, err)
		}
		mode := int64(0o644)
		if info.Mode().Perm()&0o111 != 0 {
			mode = 0o755
		}
		return regular(rel, mode, string(data)), nil
	default:
		return member{}, fmt.Errorf("%s：%w（這是 %v）", rel, errFileType, info.Mode().Type())
	}
}

// collect 照可重現的規則列出目錄裡的成員。
func collect(dir string) ([]member, error) {
	var ms []member
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error { //nolint:gosec // 走訪呼叫端給的部署包目錄是這支工具的用途
		if err != nil {
			return fmt.Errorf("走訪 %s：%w", path, err)
		}
		if path == dir {
			return nil
		}
		m, err := entry(dir, path)
		if err != nil {
			return err
		}
		ms = append(ms, m)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("讀 %s：%w", dir, err)
	}
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].hdr.Name < ms[j].hdr.Name })
	return ms, nil
}

// encode 把成員依序寫成 tar.gz。
func encode(ms []member) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, fmt.Errorf("開 gzip：%w", err)
	}
	zw.OS = 255 // 不知道：不寫產生封裝檔的作業系統
	tw := tar.NewWriter(zw)
	for _, m := range ms {
		if err := tw.WriteHeader(m.hdr); err != nil {
			return nil, fmt.Errorf("寫 %s 的標頭：%w", m.hdr.Name, err)
		}
		if _, err := tw.Write(m.data); err != nil {
			return nil, fmt.Errorf("寫 %s：%w", m.hdr.Name, err)
		}
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("收尾 tar：%w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("收尾 gzip：%w", err)
	}
	return buf.Bytes(), nil
}

// archive 把目錄打成封裝檔的位元組。
func archive(dir string) ([]byte, error) {
	ms, err := collect(dir)
	if err != nil {
		return nil, err
	}
	return encode(ms)
}

// check 把目錄照同樣的寫法打一次，和 got 逐位元組比。決定只看位元組；不同時附上成員清單的差異給人看。
func check(got []byte, dir string) error {
	want, err := archive(dir)
	if err != nil {
		return err
	}
	if bytes.Equal(got, want) {
		return nil
	}
	return fmt.Errorf("%w（%d 與 %d 位元組）%s", errMismatch, len(got), len(want), describe(got, want))
}

// describe 列出兩個封裝檔只有一邊有的成員描述（種類、權限、擁有者、時間、大小、內容雜湊前幾碼、名稱、連結目標）。
// 只給人看：讀不懂的封裝檔照實說，不影響比對的結果。
func describe(got, want []byte) string {
	g, gerr := listing(got)
	w, _ := listing(want)
	var b strings.Builder
	if gerr != nil {
		fmt.Fprintf(&b, "\n  封裝檔讀到一半出錯：%v", gerr)
	}
	count := map[string]int{}
	for _, l := range w {
		count[l]++
	}
	n := 0
	for _, l := range g {
		if count[l] > 0 {
			count[l]--
			continue
		}
		if n++; n <= 20 {
			fmt.Fprintf(&b, "\n  封裝檔多了：%s", l)
		}
	}
	for _, l := range w {
		if count[l] > 0 {
			count[l]--
			if n++; n <= 20 {
				fmt.Fprintf(&b, "\n  封裝檔少了：%s", l)
			}
		}
	}
	if n == 0 && gerr == nil {
		b.WriteString("\n  成員都一樣，差在順序、壓縮或標頭")
	}
	return b.String()
}

func listing(b []byte) ([]string, error) {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("不是 gzip：%w", err)
	}
	tr := tar.NewReader(zr)
	var out []string
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return out, fmt.Errorf("讀成員的標頭：%w", err)
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxArchive))
		if err != nil {
			return out, fmt.Errorf("讀 %s：%w", h.Name, err)
		}
		sum := "-"
		if len(data) > 0 {
			sum = fmt.Sprintf("%016x", fnv(data))
		}
		out = append(out, fmt.Sprintf("種類 %q 權限 %o 擁有者 %d/%d 時間 %d 大小 %d 內容 %s 名稱 %s 連結 %q",
			h.Typeflag, h.Mode, h.Uid, h.Gid, h.ModTime.Unix(), h.Size, sum, h.Name, h.Linkname))
	}
}

// fnv 是 64 位元的 FNV-1a：只拿來在差異清單裡分辨內容，不是安全雜湊。
func fnv(b []byte) uint64 {
	h := uint64(14695981039346656037)
	for _, c := range b {
		h ^= uint64(c)
		h *= 1099511628211
	}
	return h
}

// write 把目錄打成封裝檔寫到 out；out 已經存在就失敗（不覆寫）。
func write(dir, out string) error {
	b, err := archive(dir)
	if err != nil {
		return err
	}
	// 只有擁有者讀寫：封裝檔只在 CI 的暫存目錄裡、由同一個使用者上傳
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // 寫到呼叫端給的輸出路徑是這支工具的用途
	if err != nil {
		return fmt.Errorf("寫封裝檔（不覆寫已經存在的檔）：%w", err)
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return fmt.Errorf("寫 %s：%w", out, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("關 %s：%w", out, err)
	}
	return nil
}

// verify 讀封裝檔，和目錄照同樣寫法打出的位元組比。
func verify(archivePath, dir string) error {
	f, err := os.Open(archivePath) //nolint:gosec // 讀呼叫端給的封裝檔是這支工具的用途
	if err != nil {
		return fmt.Errorf("讀封裝檔：%w", err)
	}
	defer func() { _ = f.Close() }()
	got, err := io.ReadAll(io.LimitReader(f, maxArchive+1))
	if err != nil {
		return fmt.Errorf("讀 %s：%w", archivePath, err)
	}
	if len(got) > maxArchive {
		return fmt.Errorf("%s：%w（超過 %d 位元組）", archivePath, errTooLarge, maxArchive)
	}
	return check(got, dir)
}

func run(args []string) error {
	if len(args) != 3 {
		return errUsage
	}
	switch cmd, a, b := args[0], args[1], args[2]; cmd {
	case "write":
		return write(a, b)
	case "check":
		return verify(a, b)
	default:
		return errUsage
	}
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pack：", err)
		os.Exit(1) //nolint:forbidigo // 進入點唯一的結束碼出口
	}
}
