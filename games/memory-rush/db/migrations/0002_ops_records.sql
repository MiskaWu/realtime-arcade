-- +goose Up
-- 營運統計的逐筆紀錄（platform/opsmetrics/SPEC.md §6.2、§6.3；docs/decisions/2026-12-10-M-01.md）。
-- 結算鍵是（match_id, seat, client_seq）：一位玩家一場只坐一個座位。三張表都只增不改，和局在同一個交易寫入。
-- 遊戲那一側（mr_settlements、mr_refunds）由房間從事件組出；帳本那一側（mr_ledger_entries）由 sim 的籌碼帳寫下，兩條路徑。
-- at_ms 是 Unix 毫秒（開局時刻 + tick × 50 ms），統計分桶直接用它；id 是寫入順序，同一時刻時用來排序。

CREATE TABLE mr_settlements (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  match_id      uuid     NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
  seat          smallint NOT NULL CHECK (seat BETWEEN 0 AND 3),
  client_seq    bigint   NOT NULL CHECK (client_seq BETWEEN 0 AND 4294967295),
  at_ms         bigint   NOT NULL,
  bet           bigint   NOT NULL CHECK (bet > 0),
  payout        bigint   NOT NULL CHECK (payout >= 0),
  target        text     NOT NULL,                 -- 下注種類：目標種類的代號
  build_version text     NOT NULL
);
-- 同一個結算鍵只會結算一次。重複結算的統計不靠它（SPEC §6.2：從落庫資料另外算），契約測試會拿掉它再寫入重複資料。
CREATE UNIQUE INDEX mr_settlements_key ON mr_settlements (match_id, seat, client_seq);
CREATE INDEX mr_settlements_at ON mr_settlements (at_ms);

CREATE TABLE mr_refunds (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  match_id      uuid     NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
  seat          smallint NOT NULL CHECK (seat BETWEEN 0 AND 3),
  client_seq    bigint   NOT NULL CHECK (client_seq BETWEEN 0 AND 4294967295),
  at_ms         bigint   NOT NULL,
  amount        bigint   NOT NULL CHECK (amount > 0),
  build_version text     NOT NULL
);
CREATE UNIQUE INDEX mr_refunds_key ON mr_refunds (match_id, seat, client_seq);
CREATE INDEX mr_refunds_at ON mr_refunds (at_ms);

CREATE TABLE mr_ledger_entries (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  match_id      uuid     NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
  seat          smallint NOT NULL CHECK (seat BETWEEN 0 AND 3),
  client_seq    bigint   NOT NULL CHECK (client_seq BETWEEN 0 AND 4294967295),
  at_ms         bigint   NOT NULL,
  kind          smallint NOT NULL CHECK (kind BETWEEN 1 AND 4), -- 1 押注、2 派彩、3 輸、4 純退款（store.EntryKind）
  amount        bigint   NOT NULL CHECK (amount >= 0),
  build_version text     NOT NULL
);
CREATE INDEX mr_ledger_entries_match ON mr_ledger_entries (match_id);
CREATE INDEX mr_ledger_entries_at ON mr_ledger_entries (at_ms);

-- +goose Down
DROP TABLE mr_ledger_entries;
DROP TABLE mr_refunds;
DROP TABLE mr_settlements;
