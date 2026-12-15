package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

const (
	schemaV1   = "slots.title/v1"
	titleYAML  = "title.yaml"
	maxStrip   = 1000
	maxNominal = 1 << 15 // 每局名目抽樣次數的上限（V13）
)

var (
	titleID   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	symbolID  = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	symbolRef = regexp.MustCompile(`^[0-9A-Z]$`)
	versionID = regexp.MustCompile(`^[a-z0-9]+$`)
	fraction  = regexp.MustCompile(`^[1-9][0-9]*/[1-9][0-9]*$`)

	symbolKinds = map[string]sim.SymbolKind{"normal": sim.Normal, "wild": sim.Wild, "scatter": sim.Scatter}
)

// 資料檔的格式（engine.md §3.2–§3.5）。
type (
	titleFile struct {
		Schema string `yaml:"schema"`
		ID     string `yaml:"id"`
		Name   string `yaml:"name"`
		Grid   struct {
			Reels int `yaml:"reels"`
			Rows  int `yaml:"rows"`
		} `yaml:"grid"`
		Symbols []symbolFile `yaml:"symbols"`
		Bet     struct {
			LineBetOptions []int64 `yaml:"line_bet_options"`
		} `yaml:"bet"`
		Mechanics      []mechanicFile `yaml:"mechanics"`
		Paytable       string         `yaml:"paytable"`
		Versions       []versionFile  `yaml:"versions"`
		DefaultVersion string         `yaml:"default_version"`
		Stages         []string       `yaml:"stages"` // 沒寫是 nil：只開預備環境（V14）
	}
	symbolFile struct {
		Code string `yaml:"code"`
		ID   string `yaml:"id"`
		Name string `yaml:"name"`
		Kind string `yaml:"kind"`
	}
	mechanicFile struct {
		ID     string    `yaml:"id"`
		Params yaml.Node `yaml:"params"`
	}
	versionFile struct {
		ID    string `yaml:"id"`
		Reels string `yaml:"reels"`
		RTP   string `yaml:"rtp"`
	}
	paytableFile struct {
		Pays map[string]map[int]int64 `yaml:"pays"`
	}
	reelsFile struct {
		Strips []string `yaml:"strips"`
	}
)

// Load 載入 fsys 底下目錄 id 的那一款，照 engine.md §4 全部檢查；任何一條不成立就拒絕載入，錯誤帶檔名與欄位路徑。
func Load(fsys fs.FS, id string, reg *Registry) (*Title, error) {
	dir, err := fs.Sub(fsys, id)
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %w", id, ErrSchema, err)
	}
	l := &loader{id: id, dir: dir, reg: reg, title: &Title{}}
	for _, step := range []func() error{l.readTitle, l.symbols, l.bet, l.paytable, l.mechanics, l.declareVersions, l.buildVersions} {
		if err := step(); err != nil {
			return nil, err
		}
	}
	return l.title, nil
}

// loader 是載入一款的過程；每一步都只在前面的步驟通過之後執行。
type loader struct {
	id    string
	dir   fs.FS // 款式目錄
	reg   *Registry
	file  titleFile
	title *Title
	units int64
	steps []sim.Step
}

// bad 組出一條結構錯誤：檔名、欄位路徑、說明。
func (l *loader) bad(sentinel error, file, field, format string, args ...any) error {
	return fmt.Errorf("%s/%s：%s：%s: %w", l.id, file, field, fmt.Sprintf(format, args...), sentinel)
}

// read 讀款式目錄裡的一個檔。路徑跳不出目錄：fs.FS 不接受 .. 與絕對路徑。
func (l *loader) read(sentinel error, file string, v any) error {
	b, err := fs.ReadFile(l.dir, file)
	if err == nil {
		err = decodeStrict(b, v)
	}
	if err != nil {
		return fmt.Errorf("%s/%s: %w: %w", l.id, file, sentinel, err)
	}
	return nil
}

// V1、V2。
func (l *loader) readTitle() error {
	if err := l.read(ErrSchema, titleYAML, &l.file); err != nil {
		return err
	}
	f := &l.file
	switch {
	case f.Schema != schemaV1:
		return l.bad(ErrSchema, titleYAML, "schema", "%q 不是已知的格式版本", f.Schema)
	case !titleID.MatchString(f.ID) || f.ID != l.id:
		return l.bad(ErrSchema, titleYAML, "id", "%q 要等於目錄名，而且是小寫英數與連字號", f.ID)
	case f.Grid.Reels < 3 || f.Grid.Reels > 6:
		return l.bad(ErrSchema, titleYAML, "grid.reels", "%d 不在 3 到 6", f.Grid.Reels)
	case f.Grid.Rows < 1 || f.Grid.Rows > 5:
		return l.bad(ErrSchema, titleYAML, "grid.rows", "%d 不在 1 到 5", f.Grid.Rows)
	}
	l.title.Model = &sim.Title{ID: f.ID, Name: f.Name, Reels: f.Grid.Reels, Rows: f.Grid.Rows}
	return l.stages()
}

// V14：開放的部署環境。沒寫就只開預備環境（新款式先上預備站）；有寫就是 next、prod 裡不重複的幾個。不進版本雜湊（§3.6）。
func (l *loader) stages() error {
	s := l.file.Stages
	if s == nil {
		l.title.Stages = []string{StageNext}
		return nil
	}
	if len(s) == 0 {
		return l.bad(ErrSchema, titleYAML, "stages", "寫了就至少要有一個環境；只開預備環境就整行不寫")
	}
	for i, v := range s {
		if v != StageNext && v != StageProd {
			return l.bad(ErrSchema, titleYAML, fmt.Sprintf("stages[%d]", i), "%q 不是 %s 或 %s", v, StageNext, StageProd)
		}
		if slices.Contains(s[:i], v) {
			return l.bad(ErrSchema, titleYAML, fmt.Sprintf("stages[%d]", i), "%q 重複", v)
		}
	}
	l.title.Stages = slices.Clone(s)
	return nil
}

// V3，以及 V4 的「wild 至多一個」。
func (l *loader) symbols() error {
	codes, ids, wilds := map[string]bool{}, map[string]bool{}, 0
	for i, s := range l.file.Symbols {
		at := func(name string) string { return fmt.Sprintf("symbols[%d].%s", i, name) }
		kind, known := symbolKinds[s.Kind]
		switch {
		case !symbolRef.MatchString(s.Code):
			return l.bad(ErrSymbol, titleYAML, at("code"), "%q 要是單一字元 0–9 或 A–Z", s.Code)
		case codes[s.Code]:
			return l.bad(ErrSymbol, titleYAML, at("code"), "%q 重複", s.Code)
		case !symbolID.MatchString(s.ID):
			return l.bad(ErrSymbol, titleYAML, at("id"), "%q 要是大寫英數與底線，以字母開頭", s.ID)
		case ids[s.ID]:
			return l.bad(ErrSymbol, titleYAML, at("id"), "%q 重複", s.ID)
		case !known:
			return l.bad(ErrSymbol, titleYAML, at("kind"), "%q 不是 normal、wild、scatter", s.Kind)
		}
		def := sim.SymbolDef{Code: s.Code, ID: s.ID, Name: s.Name, Kind: kind}
		if def.Kind == sim.Wild {
			if wilds++; wilds > 1 {
				return l.bad(ErrSymbol, titleYAML, at("kind"), "wild 至多一個")
			}
		}
		codes[s.Code], ids[s.ID] = true, true
		l.title.Model.Symbols = append(l.title.Model.Symbols, def)
	}
	return nil
}

// V5。
func (l *loader) bet() error {
	const field = "bet.line_bet_options"
	opts := l.file.Bet.LineBetOptions
	if len(opts) == 0 {
		return l.bad(ErrBet, titleYAML, field, "不得為空")
	}
	for i, v := range opts {
		if v < 1 || v > sim.MaxLineBet {
			return l.bad(ErrBet, titleYAML, field, "%d 不在 1 到 %d", v, sim.MaxLineBet)
		}
		if i > 0 && v <= opts[i-1] {
			return l.bad(ErrBet, titleYAML, field, "要嚴格遞增：%d 在 %d 後面", v, opts[i-1])
		}
	}
	l.title.LineBets = opts
	return nil
}

// V6。倍數另有上限（sim.MaxPay），確保贏分不會溢位。
func (l *loader) paytable() error {
	var f paytableFile
	file := l.file.Paytable
	if err := l.read(ErrPaytable, file, &f); err != nil {
		return err
	}
	t := l.title.Model
	t.Pays = make([][]int64, len(t.Symbols))
	for i := range t.Pays {
		t.Pays[i] = make([]int64, t.Reels+1)
	}
	for _, id := range slices.Sorted(maps.Keys(f.Pays)) {
		s := slices.IndexFunc(t.Symbols, func(d sim.SymbolDef) bool { return d.ID == id })
		if s < 0 {
			return l.bad(ErrPaytable, file, "pays."+id, "沒有宣告這個符號")
		}
		for _, count := range slices.Sorted(maps.Keys(f.Pays[id])) {
			pay, field := f.Pays[id][count], fmt.Sprintf("pays.%s.%d", id, count)
			if count < 1 || count > t.Reels {
				return l.bad(ErrPaytable, file, field, "連線數不在 1 到 %d", t.Reels)
			}
			if pay < 0 || pay > sim.MaxPay {
				return l.bad(ErrPaytable, file, field, "倍數 %d 不在 0 到 %d", pay, sim.MaxPay)
			}
			t.Pays[s][count] = pay
		}
		for count := 1; count <= t.Reels; count++ {
			if t.Pays[s][count] < t.Pays[s][count-1] {
				return l.bad(ErrPaytable, file, fmt.Sprintf("pays.%s.%d", id, count), "倍數 %d 小於 %d 連的 %d", t.Pays[s][count], count-1, t.Pays[s][count-1])
			}
		}
	}
	return nil
}

// V7、V8、V13，以及 V4 的「scatter 要有機制使用」。
func (l *loader) mechanics() error {
	t := l.title.Model
	draws, usesScatter := t.Reels, false
	if len(l.file.Mechanics) == 0 {
		return l.bad(ErrMechanic, titleYAML, "mechanics", "至少要有一個判獎機制")
	}
	for i, mf := range l.file.Mechanics {
		field := fmt.Sprintf("mechanics[%d]", i)
		m, ok := l.reg.byID[mf.ID]
		if !ok {
			return l.bad(ErrMechanic, titleYAML, field, "沒有註冊機制 %q", mf.ID)
		}
		if (m.Kind() == mech.Evaluator) != (i == 0) {
			return l.bad(ErrMechanic, titleYAML, field, "第一個必須是判獎機制，其後只能是追加流程")
		}
		c, err := m.Compile(t, params{l: l, node: mf.Params})
		if err != nil {
			return fmt.Errorf("%s/%s：%s：%s: %w: %w", l.id, titleYAML, field, mf.ID, ErrMechanic, err)
		}
		info := c.Info()
		if i == 0 {
			if info.Units < 1 {
				return l.bad(ErrMechanic, titleYAML, field, "判獎機制要宣告總押注是線注的幾倍")
			}
			l.units = info.Units
		}
		draws += info.MaxDraws
		usesScatter = usesScatter || info.UsesScatter
		l.title.Mechanics = append(l.title.Mechanics, c)
		l.steps = append(l.steps, c)
	}
	if draws > maxNominal {
		return l.bad(ErrMechanic, titleYAML, "mechanics", "每局名目抽樣 %d 次，上限 %d", draws, maxNominal)
	}
	for i, c := range l.title.Mechanics[1:] { // 要用判獎機制的追加流程（mech.Binder）在這裡接上
		if b, ok := c.(mech.Binder); ok {
			if err := b.Bind(l.title.Mechanics[0]); err != nil {
				return fmt.Errorf("%s/%s：mechanics[%d]：%s: %w: %w", l.id, titleYAML, i+1, l.file.Mechanics[i+1].ID, ErrMechanic, err)
			}
		}
	}
	if i := slices.IndexFunc(t.Symbols, func(d sim.SymbolDef) bool { return d.Kind == sim.Scatter }); i >= 0 && !usesScatter {
		return l.bad(ErrSymbol, titleYAML, fmt.Sprintf("symbols[%d].kind", i), "沒有任何機制使用 scatter")
	}
	return nil
}

// params 把資料檔的機制參數交給機制（mech.Params），機制自己不做 I/O。
type params struct {
	l    *loader
	node yaml.Node
}

// Decode 解 mechanics[].params。
func (p params) Decode(v any) error {
	if p.node.IsZero() {
		return nil
	}
	b, err := yaml.Marshal(&p.node) // Node.Decode 不擋多出來的欄位，所以重新序列化再嚴格解一次
	if err != nil {
		return fmt.Errorf("讀機制參數: %w", err)
	}
	return decodeStrict(b, v)
}

// DecodeFile 解款式目錄裡的另一個檔。
func (p params) DecodeFile(name string, v any) error { return p.l.read(ErrMechanic, name, v) }

// V9、V11。
func (l *loader) declareVersions() error {
	if len(l.file.Versions) == 0 {
		return l.bad(ErrVersion, titleYAML, "versions", "至少要有一個版本")
	}
	for i, vf := range l.file.Versions {
		at := func(name string) string { return fmt.Sprintf("versions[%d].%s", i, name) }
		if !versionID.MatchString(vf.ID) {
			return l.bad(ErrVersion, titleYAML, at("id"), "%q 要是小寫英數", vf.ID)
		}
		if _, dup := l.title.Version(vf.ID); dup {
			return l.bad(ErrVersion, titleYAML, at("id"), "%q 重複", vf.ID)
		}
		rtp, ok := new(big.Rat).SetString(vf.RTP)
		if !fraction.MatchString(vf.RTP) || !ok || rtp.RatString() != vf.RTP || rtp.Cmp(big.NewRat(1, 1)) >= 0 {
			return l.bad(ErrVersion, titleYAML, at("rtp"), "%q 要是大於 0、小於 1 的既約分數 p/q", vf.RTP)
		}
		l.title.Versions = append(l.title.Versions, &Version{ID: vf.ID, RTP: rtp})
	}
	def, ok := l.title.Version(l.file.DefaultVersion)
	if !ok {
		return l.bad(ErrVersion, titleYAML, "default_version", "沒有版本 %q", l.file.DefaultVersion)
	}
	l.title.Default = def
	return nil
}

// V10、V12，並算版本雜湊。
func (l *loader) buildVersions() error {
	for i, vf := range l.file.Versions {
		var f reelsFile
		if err := l.read(ErrReels, vf.Reels, &f); err != nil {
			return err
		}
		strips, err := l.parseStrips(vf.Reels, f.Strips)
		if err != nil {
			return err
		}
		v := l.title.Versions[i]
		v.Canonical = canonicalText(&l.file, l.title.Model, l.title.Mechanics, vf, f.Strips)
		v.Hash = sha256.Sum256([]byte(v.Canonical))
		if err = l.checkRTP(v, strips, vf.Reels); err != nil {
			return err
		}
		v.Machine, err = sim.NewMachine(sim.Config{
			Title: l.title.Model, Version: v.ID, Hash: v.Hash, Strips: strips, Units: l.units, Steps: l.steps,
		})
		if err != nil {
			return fmt.Errorf("%s 的版本 %s: %w", l.id, v.ID, err)
		}
	}
	return nil
}

// parseStrips 把輪帶字串換成符號序號（V10）。
func (l *loader) parseStrips(file string, raw []string) ([][]sim.Symbol, error) {
	t := l.title.Model
	if len(raw) != t.Reels {
		return nil, l.bad(ErrReels, file, "strips", "有 %d 條，要 %d", len(raw), t.Reels)
	}
	seen := make([]bool, len(t.Symbols))
	strips := make([][]sim.Symbol, len(raw))
	for reel, text := range raw {
		field := fmt.Sprintf("strips[%d]", reel)
		codes := strings.Split(text, " ")
		if len(codes) < t.Rows || len(codes) > maxStrip {
			return nil, l.bad(ErrReels, file, field, "%d 格，要在 %d 到 %d", len(codes), t.Rows, maxStrip)
		}
		for pos, code := range codes {
			s := slices.IndexFunc(t.Symbols, func(d sim.SymbolDef) bool { return d.Code == code })
			if s < 0 {
				return nil, l.bad(ErrReels, file, field, "索引 %d 的 %q 不是已宣告的代碼（代碼之間恰好一個空白）", pos, code)
			}
			seen[s] = true
			strips[reel] = append(strips[reel], sim.Symbol(s))
		}
	}
	for s, ok := range seen {
		if !ok && t.Symbols[s].Kind != sim.Scatter {
			return nil, l.bad(ErrReels, file, "strips", "符號 %s 沒有出現在任何一條輪帶上", t.Symbols[s].ID)
		}
	}
	return strips, nil
}

// expected 記住每一版各機制理論期望值的和，鍵是 rtpKey（engine.md §8 最後一段）。只增不刪；算好的和不再被修改。
// 每個鍵一個 sync.OnceValues：同時載入同一版（平行的測試、同一個行程裡的伺服器與 bot）時只算一次，其他的等它算完。
var expected struct {
	sync.Mutex
	sums map[string]func() (*big.Rat, error)
}

// expectedSum 回傳 key 的和；第一次用 sum 算。
func expectedSum(key string, sum func() (*big.Rat, error)) (*big.Rat, error) {
	expected.Lock()
	once, ok := expected.sums[key]
	if !ok {
		if expected.sums == nil {
			expected.sums = make(map[string]func() (*big.Rat, error))
		}
		once = sync.OnceValues(sum)
		expected.sums[key] = once
	}
	expected.Unlock()
	return once()
}

// rtpKey 是版本雜湊加上各機制的實作型別。雜湊涵蓋決定結果的全部資料（§3.6：機制與參數、賠付、輪帶、宣告值），
// 機制的期望值只由它自己的參數與輪帶決定（mech.Compiled），所以同一個鍵算出來的和一定相同；
// 實作型別放進鍵，是讓換掉同一個 id 的實作（測試的替身）不會拿到別的實作算的值。
func rtpKey(hash [32]byte, ms []mech.Compiled) string {
	var b strings.Builder
	b.WriteString(hex.EncodeToString(hash[:]))
	for _, m := range ms {
		fmt.Fprintf(&b, "|%T", m)
	}
	return b.String()
}

// checkRTP 把各機制的理論期望值加總，與宣告值精確比較（V12、engine.md §8）。和在同一個行程裡依 rtpKey 只算一次：
// 連消要窮舉輪帶（-race 下一次約 18 秒），伺服器、bot 與測試每起一個就載入一次全部款式。
func (l *loader) checkRTP(v *Version, strips [][]sim.Symbol, file string) error {
	sum, err := expectedSum(rtpKey(v.Hash, l.title.Mechanics), func() (*big.Rat, error) {
		s := new(big.Rat)
		for i, m := range l.title.Mechanics {
			r, err := m.ExpectedReturn(strips)
			if err != nil {
				return nil, fmt.Errorf("%s/%s：%s 的理論期望值: %w", l.id, file, l.file.Mechanics[i].ID, err)
			}
			s.Add(s, r)
		}
		return s, nil
	})
	if err != nil {
		return err
	}
	if sum.Cmp(v.RTP) != 0 {
		return l.bad(ErrRTPMismatch, file, "版本 "+v.ID, "理論值 %s，宣告 %s", sum.RatString(), v.RTP.RatString())
	}
	return nil
}
