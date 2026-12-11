-- name: CreatePlayer :exec
INSERT INTO players (id, name, drill_id, bot_cohort) VALUES ($1, $2, sqlc.narg(drill_id), sqlc.narg(bot_cohort));

-- name: InsertMatch :exec
-- ops_fenced 照寫入守門的結果明寫（欄位預設是 true，沒照守門寫的場不進統計）。
INSERT INTO matches (id, rules_version, seed, seed_commit, final_hash, started_at, ended_at, ops_fenced)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: InsertMatchPlayer :exec
-- day 取自同一交易先寫入的 matches 列（日期只有一個定義）；局不存在時 day 為 NULL，違反 NOT NULL 而失敗。
INSERT INTO match_players (match_id, seat, player_id, score, chips, wagered, paid_out, day)
VALUES ($1, $2, $3, $4, $5, $6, $7, (SELECT m.day FROM matches m WHERE m.id = $1));

-- name: InsertReplay :exec
INSERT INTO replays (match_id, log, result) VALUES ($1, $2, $3);

-- name: DailyLeaderboard :many
-- 每人取當日最高分；同分依 player_id 排序，讓結果可重現。
-- 先在當天的座位裡（match_players_day_idx）算出前 N 名，最後才查 N 個名字：成本只跟當天的量有關（games/memory-rush/perf/explain/）。
WITH best AS (
  SELECT mp.player_id, max(mp.score) AS best_score, count(*) AS matches_played
  FROM match_players mp
  WHERE mp.day = $1 AND mp.player_id IS NOT NULL
    -- 演練的 bot 不上排行榜（只有真人）：逐列查玩家主鍵，成本仍只跟當天的座位數有關。
    AND NOT EXISTS (SELECT 1 FROM players d WHERE d.id = mp.player_id AND d.drill_id IS NOT NULL)
  GROUP BY mp.player_id
  ORDER BY best_score DESC, mp.player_id
  LIMIT $2
)
SELECT b.player_id::uuid AS player_id, p.name, b.best_score::bigint AS best_score, b.matches_played::int AS matches_played
FROM best b
JOIN players p ON p.id = b.player_id
ORDER BY b.best_score DESC, b.player_id;

-- name: GetReplay :one
SELECT log, result FROM replays WHERE match_id = $1;

-- name: SeatsByPlayers :many
-- 演練對帳（tools/gameday）：這些玩家在 match_players 的每一列，依局與座位排序。只讀。
SELECT mp.match_id, mp.seat, mp.player_id::uuid AS player_id, mp.score, mp.chips, mp.wagered, mp.paid_out
FROM match_players mp
WHERE mp.player_id = ANY(@player_ids::uuid[])
ORDER BY mp.match_id, mp.seat;
