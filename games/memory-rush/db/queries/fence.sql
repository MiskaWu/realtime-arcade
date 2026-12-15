-- 完整界線的登記、水位與界線（db/migrations/0004_ops_fence.sql）。
-- 時刻參數 now 為 NULL 時用資料庫的時鐘（正式環境）；測試注入共用的假時鐘。

-- name: LockBoundary :one
SELECT published FROM mr_ops_boundary WHERE id = 1 FOR UPDATE;

-- name: RegisterWriter :one
-- 水位的初值取「現在」與「已發布界線」較晚的一個：新行程的資料不會落在已回報的界線之前。
INSERT INTO mr_ops_writers (id, watermark, lease_until, registered_at)
SELECT sqlc.arg(id)::uuid,
       GREATEST(date_trunc('milliseconds', COALESCE(sqlc.narg(now)::timestamptz, now())), b.published),
       COALESCE(sqlc.narg(now)::timestamptz, now()) + make_interval(secs => sqlc.arg(lease_secs)::float8),
       COALESCE(sqlc.narg(now)::timestamptz, now())
FROM mr_ops_boundary b WHERE b.id = 1
RETURNING watermark;

-- name: CountRegistration :exec
UPDATE mr_ops_boundary SET registrations = registrations + 1 WHERE id = 1;

-- name: AdvanceWriter :one
-- 續約並推進水位：候選值以「現在」封頂，水位只往前。已被標成下線就更新不到列。
UPDATE mr_ops_writers
SET watermark = GREATEST(watermark, LEAST(sqlc.arg(floor)::timestamptz, date_trunc('milliseconds', COALESCE(sqlc.narg(now)::timestamptz, now())))),
    lease_until = COALESCE(sqlc.narg(now)::timestamptz, now()) + make_interval(secs => sqlc.arg(lease_secs)::float8)
WHERE id = sqlc.arg(id)::uuid AND NOT down
RETURNING watermark;

-- name: RetireWriter :exec
UPDATE mr_ops_writers SET down = true WHERE id = $1;

-- name: MarkExpiredWriters :execrows
-- 租約過期的行程標成下線。會等那個行程手上持有共享鎖的寫入結束（一般更新與 FOR SHARE 互斥）。
UPDATE mr_ops_writers SET down = true
WHERE NOT down AND lease_until < COALESCE(sqlc.narg(now)::timestamptz, now());

-- name: ShareWriter :one
-- 寫入守門：對自己的登記列取共享鎖到交易結束，標成下線與推進水位都要等它。
SELECT watermark, down FROM mr_ops_writers WHERE id = $1 FOR SHARE;

-- name: LiveFloor :one
-- 活著的行程裡最小的水位，再以「現在」封頂。沒有活著的行程時就是「現在」。
SELECT LEAST(
  COALESCE(MIN(watermark) FILTER (WHERE NOT down), 'infinity'::timestamptz),
  date_trunc('milliseconds', COALESCE(sqlc.narg(now)::timestamptz, now()))
)::timestamptz AS floor
FROM mr_ops_writers;

-- name: PublishBoundary :exec
UPDATE mr_ops_boundary SET published = $1 WHERE id = 1;
