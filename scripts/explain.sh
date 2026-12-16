#!/usr/bin/env bash
# make explain：在 podman 的 PostgreSQL 開一個暫時 schema，套遷移、灌一份接近上線規模的假資料，
# 對每日排行榜、重播讀取、一局落庫與 GM 的局紀錄查詢（清單、明細）跑 EXPLAIN (ANALYZE, BUFFERS)，結果存 games/<id>/perf/explain/<日期>-<commit>.txt。
# GM 的查詢直接從 games/<id>/db/queries/gm.sql 取（sqlc.arg 照第一次出現的順序換成 $1、$2…，和 sqlc 產生的一樣），不另抄一份。
# 規模可調：DAYS（預設 30）、MATCHES_PER_DAY（預設 4000）、PLAYERS（預設 20000）。
# 用容器內的 psql，主機不用裝 client。成功時最後一行印「explain：完成」。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
source scripts/lib/games.sh
G=$(one_game) || exit 1
PODMAN=${PODMAN:-podman}
PG_NAME=${PG_NAME:-memoryrush-pg}
DAYS=${DAYS:-30}
MATCHES_PER_DAY=${MATCHES_PER_DAY:-4000}
PLAYERS=${PLAYERS:-20000}

commit=$(scripts/commit-id.sh) || exit 1
schema="explain_$(date +%s)"
out="games/$G/perf/explain/$(TZ=Asia/Taipei date +%Y%m%d-%H%M%S)-$commit.txt"
mkdir -p games/$G/perf/explain || exit 1

psql() { "$PODMAN" exec -i "$PG_NAME" psql -U memoryrush -d memoryrush -v ON_ERROR_STOP=1 -q "$@"; }
trap 'psql -c "DROP SCHEMA IF EXISTS $schema CASCADE" >/dev/null 2>&1' EXIT

up=$(sed -n '/^-- +goose Up/,/^-- +goose Down/p' games/$G/db/migrations/*.sql | grep -v '^-- +goose') || exit 1
{
  echo "CREATE SCHEMA $schema; SET search_path TO $schema;"
  echo "$up"
} | psql >/dev/null || { echo "套遷移失敗"; exit 1; }

# 假資料：每局 4 席，前兩席是真人（從 PLAYERS 人裡挑），後兩席是 bot（player_id NULL）。
# 最後一天的局附 16 KB 重播（GetReplay 量的是 TOAST 讀取），真人座位各附 40 筆結算與 2 筆退款（GM 明細量的是這兩張表的索引）。
psql >/dev/null <<SQL || { echo "灌資料失敗"; exit 1; }
SET search_path TO $schema;
INSERT INTO players (id, name)
  SELECT md5('p' || g)::uuid, 'P' || g FROM generate_series(1, $PLAYERS) g;
INSERT INTO matches (id, rules_version, seed, seed_commit, final_hash, started_at, ended_at)
  SELECT md5('m' || g)::uuid, 1, sha256(int4send(g)), sha256(sha256(int4send(g))), g,
         ts - interval '93 seconds', ts
  FROM (SELECT g, timestamptz '2026-11-05 00:00+08' + (g::double precision / $MATCHES_PER_DAY) * interval '1 day' AS ts
        FROM generate_series(0, $DAYS * $MATCHES_PER_DAY - 1) g) s;
INSERT INTO match_players (match_id, seat, player_id, score, chips, wagered, paid_out, day)
  SELECT m.id, seat,
         CASE WHEN seat < 2 THEN md5('p' || (1 + (g::bigint * 7919 + seat * 104729) % $PLAYERS))::uuid END,
         (g::bigint * 2654435761 + seat * 40503) % 3000, 1000, 500, 480, m.day
  FROM generate_series(0, $DAYS * $MATCHES_PER_DAY - 1) g
  CROSS JOIN generate_series(0, 3) seat
  JOIN matches m ON m.id = md5('m' || g)::uuid;
INSERT INTO replays (match_id, log, result)
  SELECT id, decode(repeat(md5(id::text), 512), 'hex'), sha256(int4send(final_hash::int))
  FROM matches WHERE day = (SELECT max(day) FROM matches);
INSERT INTO mr_settlements (match_id, seat, client_seq, at_ms, bet, payout, target, build_version)
  SELECT mp.match_id, mp.seat, q * 3, 1000 + q * 2000, 10, (q % 3) * 10, 'cache', 'sha-0000000'
  FROM match_players mp CROSS JOIN generate_series(0, 39) q
  WHERE mp.player_id IS NOT NULL AND mp.day = (SELECT max(day) FROM matches);
INSERT INTO mr_refunds (match_id, seat, client_seq, at_ms, amount, build_version)
  SELECT mp.match_id, mp.seat, q * 3 + 1, 1500 + q * 2000, 10, 'sha-0000000'
  FROM match_players mp CROSS JOIN generate_series(0, 1) q
  WHERE mp.player_id IS NOT NULL AND mp.day = (SELECT max(day) FROM matches);
ANALYZE;
SQL

day=$(psql -At -c "SELECT max(day) FROM $schema.matches") || exit 1
replay=$(psql -At -c "SELECT match_id FROM $schema.replays LIMIT 1") || exit 1
# GM：查詢日往前 7 天裡座位最多的真人（清單的最壞情況），和他在查詢日的一局（明細）
gm_player=$(psql -At -c "SELECT player_id FROM $schema.match_players WHERE player_id IS NOT NULL AND day > date '$day' - 7 GROUP BY player_id ORDER BY count(*) DESC, player_id LIMIT 1") || exit 1
IFS='|' read -r gm_match gm_seat < <(psql -At -c "SELECT match_id, seat FROM $schema.match_players WHERE player_id = '$gm_player' AND day = '$day' ORDER BY match_id LIMIT 1") || exit 1
[[ -n "$gm_match" ]] || { echo "找不到 GM 明細要查的局"; exit 1; }
# gmq 從 gm.sql 取出一個具名查詢：去掉註解行，sqlc.arg(名稱) 照第一次出現的順序換成 $1、$2…
gmq() {
  NAME="$1" perl -0ne 'my ($q) = /^-- name: \Q$ENV{NAME}\E .*?\n(.*?;)/ms or die "gm.sql 沒有 $ENV{NAME}\n"; $q =~ s/^--.*\n//mg; my (%n, $i); $q =~ s{sqlc\.arg\((\w+)\)}{"\$" . ($n{$1} //= ++$i)}ge; print $q' "games/$G/db/queries/gm.sql"
}
gm_list=$(gmq GMMatches) && gm_seat_q=$(gmq GMSeat) && gm_sets=$(gmq GMSettlements) && gm_refs=$(gmq GMRefunds) || exit 1

{
  echo "# EXPLAIN (ANALYZE, BUFFERS)：每日排行榜、重播讀取、一局落庫、GM 的局紀錄查詢"
  echo "# commit $commit；$(TZ=Asia/Taipei date '+%Y-%m-%d %H:%M %Z')；$(psql -At -c 'SHOW server_version')（podman，預設設定）"
  echo "# 規模：$DAYS 天 × $MATCHES_PER_DAY 局／天 = $((DAYS * MATCHES_PER_DAY)) 局、$((DAYS * MATCHES_PER_DAY * 4)) 筆座位、$PLAYERS 位玩家；查詢日 $day"
  echo "# 查詢文字與 games/$G/db/queries/store.sql 相同（PREPARE 模擬 sqlc 的參數化查詢）；SaveMatch 的座位只量一筆（實際一局四筆）"
  echo "# GM 的查詢從 games/$G/db/queries/gm.sql 取；清單查 $gm_player（7 天裡座位最多的真人），明細查他在 $day 的一局（40 筆結算、2 筆退款）"
  echo
  psql <<SQL
SET search_path TO $schema;
\echo '## DailyLeaderboard（limit 20）'
PREPARE lb(date, int) AS
WITH best AS (
  SELECT mp.player_id, max(mp.score) AS best_score, count(*) AS matches_played
  FROM match_players mp
  WHERE mp.day = \$1 AND mp.player_id IS NOT NULL
  GROUP BY mp.player_id
  ORDER BY best_score DESC, mp.player_id
  LIMIT \$2
)
SELECT b.player_id::uuid AS player_id, p.name, b.best_score::bigint AS best_score, b.matches_played::int AS matches_played
FROM best b
JOIN players p ON p.id = b.player_id
ORDER BY b.best_score DESC, b.player_id;
EXPLAIN (ANALYZE, BUFFERS) EXECUTE lb('$day', 20);
\echo
\echo '## GetReplay'
PREPARE rp(uuid) AS SELECT log, result FROM replays WHERE match_id = \$1;
EXPLAIN (ANALYZE, BUFFERS) EXECUTE rp('$replay');
\echo
\echo '## SaveMatch（一局：matches 1 筆、match_players 4 筆、replays 1 筆，單一交易；量完回滾）'
BEGIN;
EXPLAIN (ANALYZE, BUFFERS) INSERT INTO matches (id, rules_version, seed, seed_commit, final_hash, started_at, ended_at)
  VALUES ('00000000-0000-0000-0000-000000000001', 1, sha256('x'), sha256(sha256('x')), 1, now() - interval '93 seconds', now());
PREPARE mp(uuid, smallint, uuid, bigint, bigint, bigint, bigint) AS
INSERT INTO match_players (match_id, seat, player_id, score, chips, wagered, paid_out, day)
VALUES (\$1, \$2, \$3, \$4, \$5, \$6, \$7, (SELECT m.day FROM matches m WHERE m.id = \$1));
EXPLAIN (ANALYZE, BUFFERS) EXECUTE mp('00000000-0000-0000-0000-000000000001', 0, md5('p1')::uuid, 1200, 1000, 500, 480);
EXPLAIN (ANALYZE, BUFFERS) INSERT INTO replays (match_id, log, result)
  VALUES ('00000000-0000-0000-0000-000000000001', decode(repeat(md5('r'), 512), 'hex'), sha256('r'));
ROLLBACK;
\echo
\echo '## GMMatches（GM 清單：7 天、第一頁，處理程式多讀一筆：max_rows 51）'
PREPARE gl AS $gm_list
EXPLAIN (ANALYZE, BUFFERS) EXECUTE gl(date '$day' - 6, '$day', '$gm_player', false, 0, '00000000-0000-0000-0000-000000000000', 51);
\echo
\echo '## GMMatches（GM 清單：翻頁，游標在查詢日中午）'
EXPLAIN (ANALYZE, BUFFERS) EXECUTE gl(date '$day' - 6, '$day', '$gm_player', true, floor(extract(epoch FROM timestamptz '$day 12:00+08') * 1000)::bigint, 'ffffffff-ffff-ffff-ffff-ffffffffffff', 51);
\echo
\echo '## GMSeat（GM 明細的表頭）'
PREPARE gs AS $gm_seat_q
EXPLAIN (ANALYZE, BUFFERS) EXECUTE gs('$gm_match', '$gm_player', date '$day' - 90);
\echo
\echo '## GMSettlements（GM 明細的結算，max_rows 501）'
PREPARE gt AS $gm_sets
EXPLAIN (ANALYZE, BUFFERS) EXECUTE gt('$gm_match', $gm_seat, 501);
\echo
\echo '## GMRefunds（GM 明細的退款，max_rows 501）'
PREPARE gr AS $gm_refs
EXPLAIN (ANALYZE, BUFFERS) EXECUTE gr('$gm_match', $gm_seat, 501);
SQL
} >"$out" || { echo "EXPLAIN 失敗"; exit 1; }

echo "結果：$out"
grep -E "^(##|Execution Time| *Execution Time)" "$out" | sed 's/^ *//'
echo "explain：完成"
