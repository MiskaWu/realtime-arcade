-- 營運統計的逐筆紀錄（db/migrations/0002_ops_records.sql）。

-- name: InsertSettlements :copyfrom
INSERT INTO mr_settlements (match_id, seat, client_seq, at_ms, bet, payout, target, build_version)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: InsertRefunds :copyfrom
INSERT INTO mr_refunds (match_id, seat, client_seq, at_ms, amount, build_version)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: InsertLedgerEntries :copyfrom
INSERT INTO mr_ledger_entries (match_id, seat, client_seq, at_ms, kind, amount, build_version)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: OpsMatchIDs :many
-- 碰到範圍的場：任何一筆紀錄的時刻、或結束時刻落在 [from, to) 內。同一個結算鍵的紀錄都屬於同一場（store.OpsReader）。
-- 沒過寫入守門的場（ops_fenced）整場不讀（RULES.md「完整界線」）。
SELECT u.id::uuid AS id FROM (
  SELECT m.id FROM matches m WHERE m.ended_at >= sqlc.arg(from_at)::timestamptz AND m.ended_at < sqlc.arg(to_at)::timestamptz
  UNION SELECT s.match_id FROM mr_settlements s WHERE s.at_ms >= sqlc.arg(from_ms)::bigint AND s.at_ms < sqlc.arg(to_ms)::bigint
  UNION SELECT r.match_id FROM mr_refunds r WHERE r.at_ms >= sqlc.arg(from_ms)::bigint AND r.at_ms < sqlc.arg(to_ms)::bigint
  UNION SELECT l.match_id FROM mr_ledger_entries l WHERE l.at_ms >= sqlc.arg(from_ms)::bigint AND l.at_ms < sqlc.arg(to_ms)::bigint
) u JOIN matches f ON f.id = u.id WHERE NOT f.ops_fenced;

-- name: OpsMatchesByID :many
SELECT id, rules_version, ended_at FROM matches WHERE id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY id;

-- name: OpsSeatsByMatch :many
-- 座位連同玩家的演練身分（補位 bot 沒有玩家，三欄都是 NULL）。
SELECT mp.match_id, mp.seat, mp.player_id, p.drill_id, p.bot_cohort
FROM match_players mp LEFT JOIN players p ON p.id = mp.player_id
WHERE mp.match_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: OpsSettlementsByMatch :many
SELECT match_id, seat, client_seq, at_ms, bet, payout, target, build_version
FROM mr_settlements WHERE match_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY id;

-- name: OpsRefundsByMatch :many
SELECT match_id, seat, client_seq, at_ms, amount, build_version
FROM mr_refunds WHERE match_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY id;

-- name: OpsLedgerEntriesByMatch :many
SELECT match_id, seat, client_seq, at_ms, kind, amount, build_version
FROM mr_ledger_entries WHERE match_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY id;
