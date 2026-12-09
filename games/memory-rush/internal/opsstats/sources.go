package opsstats

import pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"

// 欄位來源的實作路徑（每個數字可點開看到來源）。
const (
	enginePath = "games/memory-rush/internal/opsstats/engine.go"
	roomPath   = "games/memory-rush/internal/room/ops.go"
)

// storeNote 是每個有實作的欄位都要寫的前提（裁決 docs/decisions/2026-12-10-M-01.md）。
const storeNote = "資料是落庫的逐筆紀錄：結算與退款紀錄由房間從命中與到期事件組出，分錄由 sim 的籌碼帳在每個動作裡寫下，" +
	"兩側在局終和局紀錄同一個交易寫入（PostgreSQL 的 mr_settlements、mr_refunds、mr_ledger_entries）。" +
	"兩個限制：整場沒落庫時兩側一起少（看 mr_persist_failed_total）；派彩金額兩側都來自同一次擊殺結算，倍率由 L1 的 RTP 測試守。" +
	"查詢找出碰到範圍的場、一次讀一整場在 Go 裡算（歸屬與重複都在整場上算完才套範圍與過濾），下面是等價的 SQL 寫法。"

// 等價的查詢文字。bucket() 是 SPEC §4 的分桶（台北時間），<group_by>、<filter> 是請求的分組與過濾。
const (
	qSettlements = `SELECT bucket(s.at_ms), <group_by>, SUM(s.bet), SUM(s.payout), COUNT(*), SUM(s.bet * s.bet), COUNT(DISTINCT (s.match_id, s.seat))
FROM mr_settlements s JOIN match_players mp USING (match_id, seat)  -- player_kind：mp.player_id 為 NULL 是補位 bot
WHERE s.at_ms >= :from AND s.at_ms < :to AND <filter>
GROUP BY 1, <group_by>`
	qRefunds = `SELECT bucket(r.at_ms), <group_by>, SUM(r.amount)  -- bet_type 是空字串
FROM mr_refunds r JOIN match_players mp USING (match_id, seat)
WHERE r.at_ms >= :from AND r.at_ms < :to AND <filter>
GROUP BY 1, <group_by>`
	qRounds = `-- 一場在每一列（有押注開出結果的座位的維度）各算一次，歸到 matches.ended_at
SELECT bucket(m.ended_at), <group_by>, COUNT(DISTINCT m.id)
FROM matches m JOIN (SELECT DISTINCT ON (match_id, seat) * FROM mr_settlements ORDER BY match_id, seat, at_ms, id) f ON f.match_id = m.id
WHERE m.ended_at >= :from AND m.ended_at < :to AND <filter>
GROUP BY 1, <group_by>`
	qFirst = `-- 每個結算鍵（match_id, seat, client_seq）最早的結算紀錄與最早的退款紀錄：分錄的時刻與維度跟著它們（SPEC §4、§6.3）
CREATE VIEW first_settlement AS SELECT DISTINCT ON (match_id, seat, client_seq) * FROM mr_settlements ORDER BY match_id, seat, client_seq, at_ms, id;
CREATE VIEW first_refund AS SELECT DISTINCT ON (match_id, seat, client_seq) * FROM mr_refunds ORDER BY match_id, seat, client_seq, at_ms, id`
	qLedger = `-- 押注分錄（kind 1）跟著結算紀錄、沒有就跟著退款紀錄；派彩（2）只跟有派彩的結算；純退款（4）跟著退款紀錄；輸（3）不進任何帳本值。
-- 對不上的是孤兒，用分錄自己的 at_ms。
SELECT bucket(<歸屬時刻>), <group_by>, SUM(l.amount) FILTER (WHERE l.kind = :kind)
FROM mr_ledger_entries l
LEFT JOIN first_settlement f USING (match_id, seat, client_seq)
LEFT JOIN first_refund r USING (match_id, seat, client_seq)
WHERE <歸屬時刻在範圍內> AND <filter>
GROUP BY 1, <group_by>`
	qDuplicates = `-- SPEC §6.2：每個結算鍵分三種來源（遊戲側紀錄、押注類分錄、結果類分錄），各自依（歸屬時刻, id）編號
WITH src AS (
  SELECT match_id, seat, client_seq, 0 AS source, at_ms AS at, id FROM mr_settlements
  UNION ALL SELECT match_id, seat, client_seq, 0, at_ms, id FROM mr_refunds
  UNION ALL SELECT match_id, seat, client_seq, CASE WHEN kind = 1 THEN 1 ELSE 2 END, <歸屬時刻>, id FROM mr_ledger_entries
), numbered AS (
  SELECT *, ROW_NUMBER() OVER (PARTITION BY match_id, seat, client_seq, source ORDER BY at, id) AS k FROM src
), kth AS (
  SELECT DISTINCT ON (match_id, seat, client_seq, k) * FROM numbered WHERE k >= 2 ORDER BY match_id, seat, client_seq, k, at, source
)
SELECT bucket(at), <group_by>, COUNT(*) FROM kth WHERE at >= :from AND at < :to AND <filter> GROUP BY 1, <group_by>`
)

// notProvided 是這一輪不做的欄位與理由（SPEC §6「沒提供與 0」：後台顯示「無資料」）。
var notProvided = []struct{ field, why string }{
	{"OperationsValues.distinct_players", "還沒有工作階段紀錄（跨場的欄位，不在裁決 M-01 第 6 點的讀法內；第二輪）"},
	{"OperationsValues.new_players", "還沒有工作階段紀錄（第二輪）"},
	{"OperationsValues.sessions_ended", "還沒有工作階段紀錄（第二輪）"},
	{"OperationsValues.session_seconds_sum", "還沒有工作階段紀錄（第二輪）"},
	{"OperationsValues.session_duration", "還沒有工作階段紀錄（第二輪）"},
	{"OperationsValues.online_peak", "還沒有在線取樣（第二輪）"},
	{"OperationsValues.online_sample_sum", "還沒有在線取樣（第二輪）"},
	{"OperationsValues.schedule_lateness", "還沒有落庫的 tick 排程延遲（目前只有 Prometheus 指標；第二輪）"},
	{"OperationsValues.bet_ack_latency", "還沒有伺服器端的開火確認延遲（第二輪）"},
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
func sources() []*pb.MetricSource {
	store := func(field, what, query string) *pb.MetricSource {
		return &pb.MetricSource{Field: field, Kind: pb.SourceKind_SOURCE_KIND_STORE_QUERY, Description: what + storeNote, Query: query, CodePath: enginePath}
	}
	ledger := func(field, what, query string) *pb.MetricSource {
		return &pb.MetricSource{Field: field, Kind: pb.SourceKind_SOURCE_KIND_LEDGER_QUERY, Description: what + storeNote, Query: query, CodePath: enginePath}
	}
	const ledgerWhat = "籌碼帳分錄的金額加總（sim 的 Ledger 在每個動作裡寫下，和房間從事件組出的結算紀錄是兩條程式路徑）。"
	out := make([]*pb.MetricSource, 0, 16+len(notProvided))
	out = append(out,
		store("EconomyValues.wager_total", "結算紀錄的押注加總：一發命中（擊殺、未擊殺、假貨）一筆，歸到命中的時刻。", qSettlements),
		store("EconomyValues.payout_total", "結算紀錄的派彩加總：真擊殺入帳 押注 × 倍率，未擊殺與假貨是 0。", qSettlements),
		store("EconomyValues.settlements", "結算紀錄的筆數；退款不算。", qSettlements),
		store("EconomyValues.event_wager_sq_sum", "每發命中的押注平方和；一發就是一個結算事件（SETTLEMENT_SCOPE_PER_WAGER）。列不是單一（RTP 版本, 下注種類）時不帶。", qSettlements),
		store("EconomyValues.refund_total", "退款紀錄的金額加總：子彈逾時或局終仍在飛，押注全額退回；下注種類是空字串。", qRefunds),
		store("EconomyValues.distinct_players", "結算紀錄裡不同玩家的數目（和 settlements 同一個母體）；補位 bot 一場一個座位算一位。", qSettlements),
		store("OperationsValues.rounds", "一場算一局，歸到場結束的時刻；只算這一列的玩家有押注開出結果的場。", qRounds),
		store("OperationsValues.duplicate_settlements", "依結算鍵（玩家, （場次, 用戶端序號））把遊戲側紀錄、押注分錄、結果分錄分成三種來源，照 SPEC §6.2 第 3 點算第 k 次重複；不是寫入時的計數。", qFirst),
		store("OperationsValues.duplicate_settlements", "（同上，第二段）", qDuplicates),
		ledger("OperationsValues.ledger_wager_total", "押注分錄："+ledgerWhat, qFirst),
		ledger("OperationsValues.ledger_wager_total", "（同上，第二段）", qLedger),
		ledger("OperationsValues.ledger_payout_total", "派彩分錄："+ledgerWhat, qFirst),
		ledger("OperationsValues.ledger_payout_total", "（同上，第二段）", qLedger),
		ledger("OperationsValues.ledger_refund_total", "純退款分錄："+ledgerWhat, qFirst),
		ledger("OperationsValues.ledger_refund_total", "（同上，第二段）", qLedger),
	)
	for _, n := range notProvided {
		out = append(out, &pb.MetricSource{Field: n.field, Kind: pb.SourceKind_SOURCE_KIND_NOT_PROVIDED, Description: n.why, CodePath: roomPath})
	}
	return out
}
