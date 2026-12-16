// Package opsstats 是老虎機的營運統計端點（platform/opsmetrics/SPEC.md、ADR-0002）：
// 統計紀錄（Journal）收下每一局與每一筆分錄的副本，統計查詢只從它算；Describe 與 QueryStats 經 platform/svclink 的統計監聽，要營運金鑰。
//
// 老虎機沒有資料庫：帳戶、局紀錄、分錄都在記憶體儲存（settle.Memory），它會修剪舊局、移除最久沒動的玩家，重啟就清空。
// 所以統計另存一份只增不改的紀錄，不跟著修剪與移除；重啟一樣清空。完整界線照 SPEC §4 記憶體儲存的過渡規則，
// 四條性質只在同一次啟動之內成立（Stamp、snapshot）。
// 待遷移：MongoDB 轉接器或 platform/ledger 接上之後，查詢改對落庫資料下。
package opsstats

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/drill"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/meter"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// 一筆紀錄的種類：結算紀錄與分錄分開存，重複結算與帳本對帳才是兩個獨立來源（SPEC §6.2、§6.3）。
type kind uint8

const (
	kindSettlement kind = iota + 1 // 一局（含它觸發的免費遊戲）：押注、派彩、收集條存量的變化
	kindWager                      // 分錄：玩家 → 莊家（押注類）
	kindPayout                     // 分錄：莊家 → 玩家（結果類）
)

// rec 是統計紀錄的一筆，64 位元組。字串都換成表的索引，塞滿時才放得進預算（TestJournalFitsItsBudget）。
// 紀錄裡沒有任何「每位玩家一份」的結構：玩家只留編號的雜湊，丟掉最舊的一塊就真的還回記憶體。
//
// 紀錄只存在記憶體。日後若落地（檔案或資料庫），加 meter 之前寫下的舊紀錄沒有它：讀成 0 時那一局的回報等於派彩，
// 和 SPEC §6 的合併規則「沒帶用派彩」同一個數，不會算錯；但那段時間第五款存入的值就沒算進回報，要在已知限制寫明是哪段時間。
type rec struct {
	at      int64    // Unix 毫秒：結算紀錄是局的時刻，分錄是它自己的時刻
	key     [16]byte // 局號（UUID 的位元組）；格式不對的分錄是零值
	amount  int64    // 結算紀錄：總押注；分錄：金額
	win     int64    // 結算紀錄：總贏分（含免費遊戲）；分錄不用
	player  uint64   // 玩家編號 SHA-256 的前 8 位元組：只用來分辨玩家，紀錄裡不留編號本身
	tag     uint32   // tags 的索引：玩家種類、演練、族群（跟著玩家，編在玩家編號裡）
	meter   int32    // 結算紀錄：這一局收集條存量的變化（局後 − 局前），回報 = win + meter（SPEC §6.1）；沒有收集條是 0
	title   uint16   // titles 的索引
	version uint16   // versions 的索引；分錄是 0（空字串）
	build   uint16   // builds 的索引：寫下這筆紀錄的行程的部署版本
	kind    kind
}

// maxBankSwing 是一局收集條存量變化的絕對值上界（engine.md §5.8）：局後存量不超過 (cells − 1) × value × 最大線注，
// 沒滿時變化是存入的值（不超過局後存量），滿格時歸零（變化是負的局前存量）。rec.meter 是 int32，放不進去時下一行編譯失敗。
const maxBankSwing = (meter.MaxCells - 1) * meter.MaxValue * sim.MaxLineBet

const _ = uint32(math.MaxInt32 - maxBankSwing)

// chunkSize 是每一塊的筆數：整塊配置、整塊丟，長大時不用搬動舊的紀錄。
const chunkSize = 4096

// DefaultLimit 是統計紀錄的上限筆數：48 塊、12 MiB。一局最多 3 筆（結算、押注、派彩），約可存 6.5 萬到 9.8 萬局。
const DefaultLimit = 48 * chunkSize

// Journal 是只增不改的統計紀錄。超過上限時整塊丟掉最舊的紀錄（Describe 的來源說明寫明），重啟清空。
type Journal struct {
	mu      sync.Mutex
	limit   int // 上限筆數（整塊計）
	build   uint16
	chunks  [][]rec
	dropped int64 // 因為上限丟掉的筆數（Describe 寫明統計從哪裡開始）
	// 完整界線（SPEC §4）：holds 是已取時刻、還沒寫完的局（Stamp 發的號碼 → 時刻，毫秒）；reported 是這次啟動回報過的最大界線。
	now      func() time.Time
	holds    map[uint64]int64
	nextHold uint64
	reported int64
	tags     []drill.Tags
	tagIndex map[drill.Tags]uint32
	titles   strTable
	versions strTable
	builds   strTable
}

// strTable 把字串換成索引；只增不刪，索引一旦發出就不變。
type strTable struct {
	list  []string
	index map[string]uint16
}

func (t *strTable) id(s string) uint16 {
	if i, ok := t.index[s]; ok {
		return i
	}
	if t.index == nil {
		t.index = map[string]uint16{}
	}
	if len(t.list) > 0xffff {
		return 0 // 表滿了（不會發生：款式、版本、部署版本都是部署時決定的）：歸到空字串
	}
	i := uint16(len(t.list))
	t.list = append(t.list, s)
	t.index[s] = i
	return i
}

// NewJournal 建立空的統計紀錄；build 是這個行程的部署版本，limit 是上限筆數（0 用 DefaultLimit），
// now 是時鐘（局的時刻與完整界線都照它）。
func NewJournal(build string, limit int, now func() time.Time) *Journal {
	if limit <= 0 {
		limit = DefaultLimit
	}
	j := &Journal{limit: max(limit, chunkSize), tagIndex: map[drill.Tags]uint32{}, now: now, holds: map[uint64]int64{}}
	j.versions.id("") // 索引 0 = 空字串：分錄沒有版本
	j.titles.id("")
	j.build = j.builds.id(build)
	return j
}

// Stamp 給一局的時刻並占住它，直到回傳的 release 被呼叫（settle 在這一局寫完或被拒之後呼叫；多呼叫幾次也一樣）。
// 占住期間完整界線停在它所在那一分鐘的開頭，所以這一局寫進來時，落的桶一定還沒回報成完成（性質 1、2）。
// 時刻不早於回報過的界線：時鐘往回撥時，新的局不會落進已經回報成完成的桶。
func (j *Journal) Stamp() (time.Time, func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	at := j.now()
	if at.UnixMilli() < j.reported {
		at = time.UnixMilli(j.reported)
	}
	j.nextHold++
	id := j.nextHold
	j.holds[id] = at.UnixMilli()
	return at, func() {
		j.mu.Lock()
		defer j.mu.Unlock()
		delete(j.holds, id)
	}
}

// Record 實作 settle.Journal：在記憶體儲存的同一個操作內呼叫，局與分錄一起生效。
// 開戶發放（平台 → 玩家）是 SPEC §6.3 的「調整」，不進任何統計，不記。
func (j *Journal) Record(player string, round *settle.Round, entries []settle.Entry) {
	j.mu.Lock()
	defer j.mu.Unlock()
	batch := make([]rec, 0, 1+len(entries))
	if round != nil {
		batch = append(batch, rec{
			at: round.At.UnixMilli(), key: roundKey(round.ID), amount: round.TotalBet, win: round.TotalWin, meter: bankChange(round),
			player: playerHash(player), tag: j.tag(player), title: j.titles.id(round.Title), version: j.versions.id(round.Version.ID),
			build: j.build, kind: kindSettlement,
		})
	}
	for _, e := range entries {
		k, who, title, ok := classify(e)
		if !ok {
			continue
		}
		batch = append(batch, rec{
			at: e.At.UnixMilli(), key: roundKey(e.Round), amount: e.Amount,
			player: playerHash(who), tag: j.tag(who), title: j.titles.id(title), build: j.build, kind: k,
		})
	}
	j.add(batch)
}

// classify 依付款與收款帳戶分出分錄種類（SPEC §6.3 的分錄種類表）；帳戶名稱見 settle 的 playerAccount、houseAccount。
// 押注：玩家 → 莊家；派彩：莊家 → 玩家。老虎機沒有純退款與和局退注。其餘（開戶發放、看不懂的帳戶）不記：
// 結算寫錯帳戶時帳本那一側就少一筆，對帳差額不為 0。
func classify(e settle.Entry) (k kind, player, title string, ok bool) {
	if p, found := strings.CutPrefix(e.From, "player/"); found {
		if t, house := strings.CutPrefix(e.To, "house/"); house {
			return kindWager, p, t, true
		}
	}
	if t, found := strings.CutPrefix(e.From, "house/"); found {
		if p, toPlayer := strings.CutPrefix(e.To, "player/"); toPlayer {
			return kindPayout, p, t, true
		}
	}
	return 0, "", "", false
}

// roundKey 把局號（小寫 UUID）換成 16 位元組；格式不對回零值，找不到任何結算紀錄，就是孤兒。
func roundKey(id string) [16]byte {
	var k [16]byte
	b, err := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	if err == nil && len(b) == len(k) {
		copy(k[:], b)
	}
	return k
}

// playerHash 是玩家編號 SHA-256 的前 8 位元組。一百萬位玩家裡有兩位撞在一起的機率約 3×10⁻⁸，
// 撞了也只讓不同玩家數少 1（結算鍵還有局號，兩位玩家的局號相同的機率可以不計）。
func playerHash(id string) uint64 {
	sum := sha256.Sum256([]byte(id))
	return binary.BigEndian.Uint64(sum[:8])
}

// tag 回傳玩家種類、演練、族群這一組的索引；組合由演練憑證的持有者決定，數量有限。
func (j *Journal) tag(player string) uint32 {
	t := drill.Of(player)
	i, ok := j.tagIndex[t]
	if !ok {
		i = uint32(len(j.tags))
		j.tags = append(j.tags, t)
		j.tagIndex[t] = i
	}
	return i
}

// add 把一次寫入的紀錄放進同一塊：最後一塊剩的格數不夠就開新塊，剩下的格子留空。
// 丟資料的單位是整塊，一次寫入（一局與它的分錄）因此一起留、一起丟，對帳不會因為丟塊而出現孤兒（SPEC §6.3）。
func (j *Journal) add(batch []rec) {
	if len(batch) == 0 {
		return
	}
	n := len(j.chunks)
	if n == 0 || len(j.chunks[n-1])+len(batch) > cap(j.chunks[n-1]) {
		j.chunks = append(j.chunks, make([]rec, 0, max(chunkSize, len(batch))))
		n++
		for len(j.chunks) > 1 && len(j.chunks)*chunkSize > j.limit {
			j.dropped += int64(len(j.chunks[0]))
			j.chunks[0] = nil
			j.chunks = j.chunks[1:]
			n--
		}
	}
	j.chunks[n-1] = append(j.chunks[n-1], batch...)
}

// view 是某一刻的一致快照：之後的寫入不影響它（只增不改；最後一塊只看當時的長度）。
type view struct {
	recs     [][]rec
	tags     []drill.Tags
	titles   []string
	versions []string
	builds   []string
	complete int64 // 完整界線（毫秒）；0 = 不提供
}

// snapshot 在同一把鎖底下取資料與完整界線（性質 3：同一個讀取點）。界線是「現在」與「最早一局還沒寫完的時刻」較早的那個，
// 往前對齊到分鐘，且不早於回報過的（性質 4，同一次啟動之內）。丟過紀錄之後，之前回報過的桶已經變了，這次啟動不再提供界線。
func (j *Journal) snapshot() view {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := view{recs: make([][]rec, len(j.chunks)), tags: j.tags, titles: j.titles.list, versions: j.versions.list, builds: j.builds.list}
	for i, c := range j.chunks {
		v.recs[i] = c[:len(c):len(c)]
	}
	if j.dropped > 0 {
		return v
	}
	c := j.now().UnixMilli()
	for _, at := range j.holds {
		c = min(c, at)
	}
	c = max(c-c%minuteMS, j.reported)
	j.reported = c
	v.complete = c
	return v
}

// each 依寫入順序走過每一筆；seq 是寫入順序（同一個時刻的紀錄依它排）。
func (v *view) each(fn func(seq int, r *rec)) {
	seq := 0
	for _, c := range v.recs {
		for i := range c {
			fn(seq, &c[i])
			seq++
		}
	}
}

// Dropped 回報因為上限丟掉了幾筆（Describe 的來源說明用）。
func (j *Journal) Dropped() int64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.dropped
}

// bankChange 是一局收集條存量的變化（局後 − 局前）。回報 = 總贏分 + 它（SPEC §6.1、engine.md §5.8）：總贏分含滿格的付出，
// 付出是局前存量加這一局存入、局後歸零，所以加上變化剛好是判獎贏分加這一局存入的值。沒有收集條的款式兩邊都是空的，變化是 0。
func bankChange(r *settle.Round) int32 {
	banked := func(m *settle.Meter) int64 {
		if m == nil {
			return 0
		}
		return m.Banked
	}
	// 絕對值不超過 maxBankSwing，放得進 int32 在編譯時檢查（上面的常數）。
	return int32(banked(r.MeterAfter) - banked(r.MeterBefore))
}
