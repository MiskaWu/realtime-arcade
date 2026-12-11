package opsstats

import (
	"sync"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
)

// 完整界線（platform/opsmetrics/SPEC.md §4，記憶體儲存的過渡規則；RULES.md「完整界線」）。
//
// 統計紀錄在記憶體裡：四條性質只在同一個行程的這一次開機之內成立，重啟或換位子之後從零重算。
// 界線取同一個讀取點（統計紀錄的鎖裡取的快照與當下時刻）的「現在往前對齊到分鐘」與「最早一注還沒了結的紀錄時刻」
// 兩者較早的，再和這次開機回報過的最大值取較大的。資料與界線出自同一份快照（性質 3）。

// minuteMs 是一分鐘的毫秒數：分鐘桶的邊界在台北時間與 UTC 都落在整分鐘（時差是整小時）。
const minuteMs = 60_000

// bounder 算一個讀取點的界線；0 表示不提供。正式的是 *memBound，性質測試換成錯誤的做法，
// 確認每條性質都抓得到（SPEC §9「完整界線」、lessons L-017）。
type bounder interface {
	// before 在取快照之前呼叫：回傳讀取點更早的回應已回報的最大界線。
	before() int64
	// bound 算這個讀取點要回報的界線；prior 是 before 的回傳值。
	bound(j *Journal, v *view, prior int64) int64
}

// memBound 是正式的做法：讀取點自己的界線（view.complete）和 prior 取較大的（性質 4，同一次開機之內）。
//
// prior 一定要在取快照之前讀。之前的回應的讀取點都在它之前，它們的界線之前的資料那時就都在了，
// 這次的快照也一定有，所以取較大的不違反性質 3。在快照之後才讀，會讀到讀取點比這次晚、卻先送達的回應的界線，
// 這次的快照可能少了那之間生效的資料（TestBoundaryCatchesWrongRules「最大值在快照之後才讀」）。
type memBound struct {
	mu   sync.Mutex
	most int64 // 這次開機回報過的最大非 0 界線
}

func (b *memBound) before() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.most
}

func (b *memBound) bound(_ *Journal, v *view, prior int64) int64 {
	c := v.complete()
	if c == 0 {
		return 0
	}
	c = max(c, prior)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.most = max(b.most, c)
	return c
}

// betState 是一注在快照裡的狀態：開了（收下或押注分錄），兩側都了結才算完。
type betState struct {
	first  int64 // 這注最早一筆紀錄的時刻：之後的發牌、結算與退款都不早於它
	round  uint64
	opened bool // 有押注分錄（帳本扣款生效）
	game   bool // 遊戲那一側了結：有結算紀錄（作廢看局）
	books  bool // 帳本那一側了結：有結果分錄或純退款分錄
}

// complete 是這個讀取點的界線（還沒和回報過的值比）。
//
//   - 統計紀錄丟過最舊的一塊就回 0：舊桶的數字已經變了，「重跑相同」做不到，這次開機之後都不提供。
//   - 還沒了結的注：押注分錄已記，但遊戲那一側（結算紀錄或局的作廢紀錄）或帳本那一側（結果或退款分錄）還缺。
//     它之後寫進來的紀錄都歸發牌或作廢的時刻，不早於它最早一筆紀錄，所以界線停在那一筆之前就不會有晚到的資料。
//   - 沒有押注紀錄的分錄（孤兒）歸自己的時刻、之後也不會搬，不擋界線。
func (v *view) complete() int64 {
	if v.dropped > 0 {
		return 0
	}
	c := v.now - v.now%minuteMs
	bets := map[skey]*betState{}
	voided := map[uint64]bool{}
	v.each(func(_ int, r *rec) {
		if r.kind == kindVoided {
			voided[r.round] = true
			return
		}
		k := keyOf(r)
		b := bets[k]
		if b == nil {
			b = &betState{first: r.at}
			bets[k] = b
		}
		b.first = min(b.first, r.at)
		switch {
		case r.kind == kindAccepted: // 扣款成功才收下，一定跟在押注分錄之後：只參與最早的時刻
		case r.kind == kindSettled:
			b.game = true
		case r.entry == sim.KindBet:
			b.opened, b.round = true, r.round
		default: // 結果分錄與純退款分錄
			b.books = true
		}
	})
	for _, b := range bets {
		if b.opened && (!b.game && !voided[b.round] || !b.books) {
			c = min(c, b.first)
		}
	}
	return c
}
