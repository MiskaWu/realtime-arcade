-- GM 監聽的局紀錄查詢（protocol.md §9；驗收 g-mr-gm-lookup）。只讀：每次在 READ ONLY 交易裡、帶陳述式等待上限（store/gm.go）。
-- 只回被查的那位玩家自己座位的資料；bot 的座位（player_id 是 NULL）比對不到玩家編號，不會被查到。
-- 結束時刻一律取到毫秒（floor）再排序與比游標：資料庫存到微秒，回應與游標是毫秒，兩邊用同一個值才不會漏列或重複。

-- name: GMMatches :many
-- 清單：玩家在日期範圍（台北，含頭尾）的座位，新的在前（結束時刻、局號）；paged 時只取游標之前的。
-- 走 match_players_day_idx（day 的範圍、player_id）。
SELECT mp.match_id, floor(extract(epoch FROM m.ended_at) * 1000)::bigint AS ended_ms, m.rules_version,
       mp.seat, mp.score, mp.chips, mp.wagered, mp.paid_out
FROM match_players mp
JOIN matches m ON m.id = mp.match_id
WHERE mp.day BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(to_day)::date
  AND mp.player_id = sqlc.arg(player_id)::uuid
  AND (NOT sqlc.arg(paged)::boolean
       OR (floor(extract(epoch FROM m.ended_at) * 1000)::bigint, mp.match_id) < (sqlc.arg(before_ms)::bigint, sqlc.arg(before_id)::uuid))
ORDER BY ended_ms DESC, mp.match_id DESC
LIMIT sqlc.arg(max_rows);

-- name: GMSeat :one
-- 明細的表頭：這位玩家在這一局的座位；局的日期不早於 since_day（90 天）。
SELECT mp.match_id, floor(extract(epoch FROM m.ended_at) * 1000)::bigint AS ended_ms, m.rules_version,
       mp.seat, mp.score, mp.chips, mp.wagered, mp.paid_out
FROM match_players mp
JOIN matches m ON m.id = mp.match_id
WHERE mp.match_id = sqlc.arg(match_id)::uuid
  AND mp.player_id = sqlc.arg(player_id)::uuid
  AND mp.day >= sqlc.arg(since_day)::date;

-- name: GMSettlements :many
-- 這個座位的結算，依 client_seq；最多 max_rows 筆（處理程式多讀一筆，超過上限就當資料異常）。走 mr_settlements_key。
SELECT client_seq, at_ms, bet, payout, target, build_version
FROM mr_settlements
WHERE match_id = sqlc.arg(match_id)::uuid AND seat = sqlc.arg(seat)::smallint
ORDER BY client_seq
LIMIT sqlc.arg(max_rows);

-- name: GMRefunds :many
-- 這個座位的退款，依 client_seq；最多 max_rows 筆。走 mr_refunds_key。
SELECT client_seq, at_ms, amount, build_version
FROM mr_refunds
WHERE match_id = sqlc.arg(match_id)::uuid AND seat = sqlc.arg(seat)::smallint
ORDER BY client_seq
LIMIT sqlc.arg(max_rows);
