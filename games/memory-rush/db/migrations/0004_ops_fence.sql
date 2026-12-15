-- +goose Up
-- 完整界線（platform/opsmetrics/SPEC.md §4；RULES.md「完整界線」；docs/acceptance/m-complete-until.md）。
-- mr_ops_writers：每個伺服器行程一列登記。水位 watermark 保證這個行程歸屬時刻早於它的資料都已落庫、之後也不會再寫；
-- 租約 lease_until 由行程定期續約，過期後統計端點把它標成下線，之後它的寫入一律被擋。
CREATE TABLE mr_ops_writers (
  id            uuid PRIMARY KEY,
  watermark     timestamptz NOT NULL,
  lease_until   timestamptz NOT NULL,
  down          boolean NOT NULL DEFAULT false,
  registered_at timestamptz NOT NULL
);

-- mr_ops_boundary：唯一一列，記統計端點回報過的最大完整界線（不倒退）。登記與算界線都對它取排他鎖。
CREATE TABLE mr_ops_boundary (
  id            smallint PRIMARY KEY CHECK (id = 1),
  published     timestamptz NOT NULL,
  registrations bigint NOT NULL DEFAULT 0
);
INSERT INTO mr_ops_boundary (id, published) VALUES (1, 'epoch');

-- ops_fenced：這一場的統計資料沒過寫入守門（行程已下線、沒登記，或歸屬時刻早於自己的水位），統計一律不讀。
-- 既有的場維持可讀（false）；之後的預設是 true：沒照守門寫的行程（例如換版期間還沒升級的舊行程）寫進來的場不進統計。
ALTER TABLE matches ADD COLUMN ops_fenced boolean NOT NULL DEFAULT false;
ALTER TABLE matches ALTER COLUMN ops_fenced SET DEFAULT true;

-- +goose Down
ALTER TABLE matches DROP COLUMN ops_fenced;
DROP TABLE mr_ops_boundary;
DROP TABLE mr_ops_writers;
