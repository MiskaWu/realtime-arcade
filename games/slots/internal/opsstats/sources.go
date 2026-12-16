package opsstats

import (
	"fmt"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 欄位來源的實作路徑（驗收 F1：每個數字可點開看到來源）。
const (
	queryPath   = "games/slots/internal/opsstats/query.go"
	journalPath = "games/slots/internal/opsstats/journal.go"
)

// journalNote 是每個有實作的欄位都要寫的前提。
const journalNote = "統計紀錄是記憶體內只增不改的紀錄：記憶體儲存在每一局結算的同一個操作內寫入局的摘要與每一筆分錄，" +
	"不跟著記憶體儲存修剪舊局、移除玩家；重啟清空，完整界線從這次啟動重新起算，到了上限丟過紀錄就不再提供。查詢以 Go 走過整份紀錄，下面是等價的 SQL 寫法。"

// 等價的查詢文字。統計紀錄有兩種表：settlements（結算紀錄）與 ledger（分錄，kind 是 wager 或 payout）。
const (
	qSettlements = `-- meter_banked_before、meter_banked_after 是局紀錄的局前、局後存量（第五款的收集條）；沒有收集條的款式是 NULL
SELECT bucket(at), <group_by>, SUM(total_bet), SUM(total_win),
       SUM(total_win + COALESCE(meter_banked_after, 0) - COALESCE(meter_banked_before, 0)),
       COUNT(*), SUM(total_bet * total_bet), COUNT(DISTINCT player)
FROM settlements
WHERE at >= :from AND at < :to AND <filter>
GROUP BY bucket(at), <group_by>`
	qRounds = `SELECT bucket(at), <group_by>, COUNT(*)
FROM settlements
WHERE at >= :from AND at < :to AND <filter>
GROUP BY bucket(at), <group_by>`
	qFirst = `-- 每個結算鍵（玩家, 款式, 局號）最早的結算紀錄：分錄的時刻與維度取它的（SPEC §6.3）
CREATE VIEW first_settlement AS
SELECT DISTINCT ON (player, title, round_id) * FROM settlements ORDER BY player, title, round_id, at, seq`
	qLedgerWager = `SELECT bucket(COALESCE(f.at, l.at)), <group_by>, SUM(l.amount)
FROM ledger l LEFT JOIN first_settlement f USING (player, title, round_id)
WHERE l.kind = 'wager' AND COALESCE(f.at, l.at) >= :from AND COALESCE(f.at, l.at) < :to AND <filter>
GROUP BY 1, <group_by>`
	qLedgerPayout = `-- 派彩分錄對上的局沒有贏分（結果不符）也是孤兒，用分錄自己的時刻
SELECT bucket(CASE WHEN f.total_win > 0 THEN f.at ELSE l.at END), <group_by>, SUM(l.amount)
FROM ledger l LEFT JOIN first_settlement f USING (player, title, round_id)
WHERE l.kind = 'payout' AND <歸屬時刻在範圍內> AND <filter>
GROUP BY 1, <group_by>`
	qDuplicates = `-- SPEC §6.2：掃全部紀錄（不限範圍），每個結算鍵分三種來源各自依（歸屬時刻, seq）編號
WITH src AS (
  SELECT player, title, round_id, 0 AS source, at, seq FROM settlements
  UNION ALL SELECT l.player, l.title, l.round_id, 1, COALESCE(f.at, l.at), l.seq FROM ledger l LEFT JOIN first_settlement f USING (player, title, round_id) WHERE l.kind = 'wager'
  UNION ALL SELECT l.player, l.title, l.round_id, 2, <派彩的歸屬時刻>, l.seq FROM ledger l LEFT JOIN first_settlement f USING (player, title, round_id) WHERE l.kind = 'payout'
), numbered AS (
  SELECT *, ROW_NUMBER() OVER (PARTITION BY player, title, round_id, source ORDER BY at, seq) AS k FROM src
), kth AS (
  SELECT DISTINCT ON (player, title, round_id, k) * FROM numbered WHERE k >= 2 ORDER BY player, title, round_id, k, at, source
)
SELECT bucket(at), <group_by>, COUNT(*) FROM kth WHERE at >= :from AND at < :to AND <filter> GROUP BY 1, <group_by>`
)

// notProvided 是這一輪不做或不適用的欄位與理由（SPEC §6「沒提供與 0」：後台顯示「無資料」）。
var notProvided = []struct{ field, why string }{
	{"OperationsValues.distinct_players", "還沒有工作階段紀錄（第二輪）"},
	{"OperationsValues.new_players", "還沒有工作階段紀錄（第二輪）"},
	{"OperationsValues.sessions_ended", "還沒有工作階段紀錄（第二輪）"},
	{"OperationsValues.session_seconds_sum", "還沒有工作階段紀錄（第二輪）"},
	{"OperationsValues.session_duration", "還沒有工作階段紀錄（第二輪）"},
	{"OperationsValues.online_peak", "還沒有在線取樣（第二輪）"},
	{"OperationsValues.online_sample_sum", "還沒有在線取樣（第二輪）"},
	{"OperationsValues.schedule_lateness", "不適用：老虎機是請求回應，沒有排程事件"},
	{"OperationsValues.bet_ack_latency", "還沒有伺服器端的下注確認延遲（第二輪）"},
	{"OperationsValues.client", "未收集：platform/opsmetrics 的收集端還沒有"},
	{"ClientValues.reports", "未收集：platform/opsmetrics 的收集端還沒有"},
	{"ClientValues.reconnect_attempts", "未收集：platform/opsmetrics 的收集端還沒有"},
	{"ClientValues.reconnect_successes", "未收集：platform/opsmetrics 的收集端還沒有"},
	{"ClientValues.reconnect_duration", "未收集：platform/opsmetrics 的收集端還沒有"},
	{"ClientValues.false_reconnects", "未收集：platform/opsmetrics 的收集端還沒有"},
	{"ClientValues.desyncs", "未收集：platform/opsmetrics 的收集端還沒有"},
	{"ClientValues.freezes", "未收集：platform/opsmetrics 的收集端還沒有"},
	{"ClientValues.visible_corrections", "未收集：platform/opsmetrics 的收集端還沒有"},
	{"ClientValues.clock_jumps", "未收集：platform/opsmetrics 的收集端還沒有"},
	{"ClientValues.bet_confirm_rtt", "未收集：platform/opsmetrics 的收集端還沒有"},
}

// sources 是 Describe.metric_sources：三個訊息的每一個欄位至少一筆（SPEC §9 第 2 項）。
func sources(dropped int64) []*pb.MetricSource {
	note := journalNote
	if dropped > 0 {
		note += fmt.Sprintf("這個行程的統計紀錄到了上限，已丟掉最舊的 %d 筆，更早的數字不完整。", dropped)
	}
	store := func(field, what, query string) *pb.MetricSource {
		return &pb.MetricSource{Field: field, Kind: pb.SourceKind_SOURCE_KIND_STORE_QUERY, Description: what + note, Query: query, CodePath: queryPath}
	}
	ledger := func(field, what, query string) *pb.MetricSource {
		return &pb.MetricSource{Field: field, Kind: pb.SourceKind_SOURCE_KIND_LEDGER_QUERY, Description: what + note, Query: query, CodePath: queryPath}
	}
	out := make([]*pb.MetricSource, 0, 15+len(notProvided))
	out = append(out,
		store("EconomyValues.wager_total", "結算紀錄的總押注加總（一局一筆，含它觸發的免費遊戲）。", qSettlements),
		store("EconomyValues.payout_total", "結算紀錄的總贏分加總：玩家帳戶的入帳，含免費遊戲。", qSettlements),
		store("EconomyValues.return_total", "每一局的回報加總（SPEC §6.1）：總贏分加這一局收集條存量的變化（局後 − 局前），也就是判獎贏分加這一局存入的值；"+
			"滿格的付出是之前存入的值延後入帳，不再算一次。沒有收集條的款式等於總贏分。每一列都帶，因為一列可能混著有收集條與沒有的局。", qSettlements),
		store("EconomyValues.settlements", "結算紀錄的筆數；重送同一局號拿回原結果，不產生新紀錄。", qSettlements),
		store("EconomyValues.event_wager_sq_sum", "每一局的總押注平方和；一局就是一個結算事件（SETTLEMENT_SCOPE_PER_WAGER）。列不是單一（RTP 版本, 款式）時不帶。", qSettlements),
		store("EconomyValues.refund_total", "恆為 0：老虎機一局是一個原子操作，扣注、開獎、派彩一起生效或一起不生效，沒有純退款。", "-- 沒有退款紀錄：恆為 0"),
		store("EconomyValues.distinct_players", "結算紀錄裡不同玩家的數目（和 settlements 同一個母體）。", qSettlements),
		store("OperationsValues.rounds", "結算紀錄的筆數：老虎機一局只有一位玩家，局數等於結算筆數。", qRounds),
		store("OperationsValues.duplicate_settlements", "依結算鍵（玩家, 款式, 局號）把結算紀錄、押注分錄、派彩分錄分成三種來源，照 SPEC §6.2 第 3 點算第 k 次重複；掃全部紀錄，不是寫入時的計數。", qFirst),
		store("OperationsValues.duplicate_settlements", "（同上，第二段）", qDuplicates),
		ledger("OperationsValues.ledger_wager_total", "押注分錄（玩家 → 莊家）的金額加總；時刻與維度取同一結算鍵最早的結算紀錄，找不到就是孤兒、用分錄自己的。分錄由結算從局紀錄推出、在同一個操作內寫入：對帳抓得到漏寫、多寫、帳戶或種類寫錯、孤兒，抓不到局紀錄本身的金額錯。", qFirst),
		ledger("OperationsValues.ledger_wager_total", "（同上，第二段）", qLedgerWager),
		ledger("OperationsValues.ledger_payout_total", "派彩分錄（莊家 → 玩家）的金額加總；歸屬同上，對上的局沒有贏分也是孤兒。開戶發放是調整，不進任何帳本值。", qFirst),
		ledger("OperationsValues.ledger_payout_total", "（同上，第二段）", qLedgerPayout),
		ledger("OperationsValues.ledger_refund_total", "恆為 0：沒有純退款分錄。", "-- 沒有純退款分錄：恆為 0"),
	)
	for _, n := range notProvided {
		out = append(out, &pb.MetricSource{Field: n.field, Kind: pb.SourceKind_SOURCE_KIND_NOT_PROVIDED, Description: n.why, CodePath: journalPath})
	}
	return out
}
