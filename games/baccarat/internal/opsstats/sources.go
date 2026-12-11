package opsstats

import (
	"fmt"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 欄位來源的實作路徑（驗收 F1：每個數字可點開看到來源）。
const (
	queryPath   = "games/baccarat/internal/opsstats/query.go"
	journalPath = "games/baccarat/internal/opsstats/journal.go"
)

// journalNote 是每個有實作的欄位都要寫的前提。
const journalNote = "統計紀錄是記憶體內只增不改的紀錄：牌桌寫收注、結算（一手的每一注，時刻是發完牌）與作廢紀錄，" +
	"記憶體帳本在每筆交易生效的同一個操作內寫分錄，兩者由不同的程式路徑寫入；重啟清空：完整界線只對這次開機成立，重啟從零重算（RULES.md「完整界線」）。" +
	"查詢以 Go 走過整份紀錄，下面是等價的 SQL 寫法。"

// 等價的查詢文字。統計紀錄有四種表：settlements（結算紀錄，一注一筆）、accepted（收下的注）、voids（作廢的局）、
// ledger（分錄，kind 是 bet、lose、push、payout、refund）。
const (
	qSettlements = `SELECT bucket(at), <group_by>, SUM(stake), SUM(returned), COUNT(*), COUNT(DISTINCT player)
FROM settlements
WHERE at >= :from AND at < :to AND <filter>
GROUP BY bucket(at), <group_by>`
	qSquares = `-- SETTLEMENT_SCOPE_SHARED_ROUND：同一手、同一列的注先加總再平方
SELECT bucket, <group_by>, SUM(w * w) FROM (
  SELECT bucket(at) AS bucket, <group_by>, round_id, SUM(stake) AS w
  FROM settlements WHERE at >= :from AND at < :to AND <filter>
  GROUP BY bucket(at), <group_by>, round_id
) GROUP BY bucket, <group_by>`
	qRounds = `SELECT bucket(at), <group_by>, COUNT(DISTINCT round_id)
FROM settlements
WHERE at >= :from AND at < :to AND <filter>
GROUP BY bucket(at), <group_by>`
	qFirst = `-- 每個結算鍵（玩家, bet_id）最早的結算紀錄、每局最早的作廢紀錄：分錄的時刻與維度取它們的（SPEC §6.3）
CREATE VIEW first_settlement AS
SELECT DISTINCT ON (player, bet_id) * FROM settlements ORDER BY player, bet_id, at, seq;
CREATE VIEW first_void AS
SELECT DISTINCT ON (round_id) * FROM voids ORDER BY round_id, at, seq`
	qRefund = `-- 作廢局不存注（SPEC §6.3）：遊戲那一側的退款＝帳本依局列出的押注分錄，時刻取作廢紀錄
SELECT bucket(v.at), <group_by>, SUM(l.amount)
FROM ledger l JOIN first_void v USING (round_id) LEFT JOIN first_settlement f USING (player, bet_id)
WHERE l.kind = 'bet' AND f.player IS NULL AND v.at >= :from AND v.at < :to AND <filter>
GROUP BY 1, <group_by>`
	qLedgerWager = `-- 歸屬：有結算紀錄用它的時刻；沒有而局作廢了用作廢時刻；都沒有而收下過是未決（不算）；連收下都沒有是孤兒（用自己的）
SELECT bucket(COALESCE(f.at, v.at, l.at)), <group_by>, SUM(l.amount)
FROM ledger l LEFT JOIN first_settlement f USING (player, bet_id) LEFT JOIN first_void v USING (round_id)
WHERE l.kind = 'bet'
  AND NOT (f.player IS NULL AND v.round_id IS NULL AND EXISTS (SELECT 1 FROM accepted a WHERE a.player = l.player AND a.bet_id = l.bet_id))
  AND <歸屬時刻在範圍內> AND <filter>
GROUP BY 1, <group_by>`
	qLedgerPayout = `-- 和局退注與派彩；結算紀錄的種類不同就是孤兒，用分錄自己的時刻
SELECT bucket(CASE WHEN f.kind = l.kind THEN f.at ELSE l.at END), <group_by>, SUM(l.amount)
FROM ledger l LEFT JOIN first_settlement f USING (player, bet_id)
WHERE l.kind IN ('push', 'payout') AND <歸屬時刻在範圍內> AND <filter>
GROUP BY 1, <group_by>`
	qLedgerRefund = `-- 純退款：局要作廢、同一個鍵要有押注分錄，否則是孤兒，用分錄自己的時刻
SELECT bucket(CASE WHEN v.round_id IS NOT NULL AND EXISTS (SELECT 1 FROM ledger b WHERE b.kind = 'bet' AND b.player = l.player AND b.bet_id = l.bet_id)
                   THEN v.at ELSE l.at END), <group_by>, SUM(l.amount)
FROM ledger l LEFT JOIN first_void v USING (round_id)
WHERE l.kind = 'refund' AND <歸屬時刻在範圍內> AND <filter>
GROUP BY 1, <group_by>`
	qDuplicates = `-- SPEC §6.2：掃全部紀錄（不限範圍），每個結算鍵分三種來源各自依（歸屬時刻, seq）編號
WITH src AS (
  SELECT player, bet_id, 0 AS source, at, seq FROM settlements
  UNION ALL SELECT player, bet_id, 1, <押注分錄的歸屬時刻（未決用自己的）>, seq FROM ledger WHERE kind = 'bet'
  UNION ALL SELECT player, bet_id, 2, <結果分錄的歸屬時刻>, seq FROM ledger WHERE kind <> 'bet'
), numbered AS (
  SELECT *, ROW_NUMBER() OVER (PARTITION BY player, bet_id, source ORDER BY at, seq) AS k FROM src
), kth AS (
  SELECT DISTINCT ON (player, bet_id, k) * FROM numbered WHERE k >= 2 ORDER BY player, bet_id, k, at, source
)
SELECT bucket(at), <group_by>, COUNT(*) FROM kth WHERE at >= :from AND at < :to AND <filter> GROUP BY 1, <group_by>`
)

// notProvided 是這一版不做的欄位與理由（SPEC §6「沒提供與 0」：後台顯示「無資料」）。
var notProvided = []struct{ field, why string }{
	{"OperationsValues.distinct_players", "還沒有工作階段紀錄"},
	{"OperationsValues.new_players", "還沒有工作階段紀錄"},
	{"OperationsValues.sessions_ended", "還沒有工作階段紀錄"},
	{"OperationsValues.session_seconds_sum", "還沒有工作階段紀錄"},
	{"OperationsValues.session_duration", "還沒有工作階段紀錄"},
	{"OperationsValues.online_peak", "還沒有在線取樣"},
	{"OperationsValues.online_sample_sum", "還沒有在線取樣"},
	{"OperationsValues.schedule_lateness", "還沒有排程延遲的量測"},
	{"OperationsValues.bet_ack_latency", "還沒有伺服器端的下注確認延遲"},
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
	out := make([]*pb.MetricSource, 0, 20+len(notProvided))
	out = append(out,
		store("EconomyValues.wager_total", "結算紀錄的本金加總（一注一筆）。已扣款、還沒開出結果的注不算。", qSettlements),
		store("EconomyValues.payout_total", "結算紀錄拿回的積分加總：派彩含本金；和局時閒、莊的注退回也算（SPEC §6.1）。", qSettlements),
		store("EconomyValues.settlements", "結算紀錄的筆數；同一個 bet_id 重送拿回第一次的結果，不產生新紀錄；純退款不算。", qSettlements),
		store("EconomyValues.event_wager_sq_sum", "同一手、同一列的注先加總再平方，再對每一手相加（SETTLEMENT_SCOPE_SHARED_ROUND）。列不是單一（RTP 版本, 下注種類）時不帶。", qSquares),
		store("EconomyValues.refund_total", "作廢局的退款。", qFirst),
		ledger("EconomyValues.refund_total", "百家樂作廢局不存注（table.md §10），所以遊戲那一側的退款是帳本依局列出的押注分錄、時刻取作廢紀錄：押注差額與退款差額不是獨立對帳（SPEC §6.3）。", qRefund),
		store("EconomyValues.distinct_players", "結算紀錄裡不同玩家的數目（和 settlements 同一個母體；只有退款的玩家不算）。", qSettlements),
		store("OperationsValues.rounds", "這一列的玩家有押注開出結果的手數，歸發完牌的時刻；作廢與沒人押的手不算；一手多種玩家時每列各算一次。", qRounds),
		store("OperationsValues.duplicate_settlements", "依結算鍵（玩家, bet_id）把結算紀錄、押注分錄、結果分錄分成三種來源，照 SPEC §6.2 第 3 點算第 k 次重複；掃全部紀錄，不是寫入時的計數。", qFirst),
		store("OperationsValues.duplicate_settlements", "（同上，第二段）", qDuplicates),
		ledger("OperationsValues.ledger_wager_total", "押注分錄的金額加總，含之後被退款的；歸屬見查詢。", qFirst),
		ledger("OperationsValues.ledger_wager_total", "（同上，第二段）", qLedgerWager),
		ledger("OperationsValues.ledger_payout_total", "和局退注與派彩分錄的金額加總（含本金）；輸的分錄不進任何帳本值；新玩家的起始積分是調整，不記。", qFirst),
		ledger("OperationsValues.ledger_payout_total", "（同上，第二段）", qLedgerPayout),
		ledger("OperationsValues.ledger_refund_total", "純退款分錄的金額加總。", qFirst),
		ledger("OperationsValues.ledger_refund_total", "（同上，第二段）", qLedgerRefund),
	)
	for _, n := range notProvided {
		out = append(out, &pb.MetricSource{Field: n.field, Kind: pb.SourceKind_SOURCE_KIND_NOT_PROVIDED, Description: n.why, CodePath: journalPath})
	}
	return out
}
