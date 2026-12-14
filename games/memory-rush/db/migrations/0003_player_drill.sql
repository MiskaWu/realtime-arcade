-- +goose NO TRANSACTION
-- +goose Up
-- 演練身分（platform/opsmetrics/SPEC.md §3；docs/acceptance/m-drill.md）：只有演練登入建立的玩家才有，兩欄一起給；
-- 訪客兩欄都是 NULL。統計讀場時跟著座位讀出來，分出演練的 bot。既有的玩家都是訪客，不用回填。
-- 約束先以 NOT VALID 加上（只短暫鎖表，不掃既有的列），再另外驗（驗的時候不擋讀寫）；
-- 分在兩個交易才有這個效果，所以這支遷移不包在交易裡（資安快審的建議）。
ALTER TABLE players
  ADD COLUMN drill_id   text,
  ADD COLUMN bot_cohort text,
  ADD CONSTRAINT players_drill_ck CHECK (
    (drill_id IS NULL AND bot_cohort IS NULL)
    OR (drill_id ~ '^[a-z0-9-]{1,40}$' AND bot_cohort ~ '^[a-z0-9-]{1,40}$')
  ) NOT VALID;

ALTER TABLE players VALIDATE CONSTRAINT players_drill_ck;

-- +goose Down
ALTER TABLE players DROP CONSTRAINT players_drill_ck, DROP COLUMN bot_cohort, DROP COLUMN drill_id;
