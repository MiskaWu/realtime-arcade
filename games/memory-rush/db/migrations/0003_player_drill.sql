-- +goose Up
-- 演練身分（platform/opsmetrics/SPEC.md §3；docs/acceptance/m-drill.md）：只有演練登入建立的玩家才有，兩欄一起給；
-- 訪客兩欄都是 NULL。統計讀場時跟著座位讀出來，分出演練的 bot。既有的玩家都是訪客，不用回填。
ALTER TABLE players
  ADD COLUMN drill_id   text,
  ADD COLUMN bot_cohort text,
  ADD CONSTRAINT players_drill_ck CHECK (
    (drill_id IS NULL AND bot_cohort IS NULL)
    OR (drill_id ~ '^[a-z0-9-]{1,40}$' AND bot_cohort ~ '^[a-z0-9-]{1,40}$')
  );

-- +goose Down
ALTER TABLE players DROP CONSTRAINT players_drill_ck, DROP COLUMN bot_cohort, DROP COLUMN drill_id;
