-- +goose Up
CREATE TABLE players (
  id          uuid PRIMARY KEY,
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 16),
  created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE matches (
  id            uuid PRIMARY KEY,
  rules_version int  NOT NULL,
  seed          bytea NOT NULL CHECK (octet_length(seed) = 32),
  seed_commit   bytea NOT NULL CHECK (octet_length(seed_commit) = 32),
  final_hash    bigint NOT NULL, -- uint64 以位元原樣存成 int64
  started_at    timestamptz NOT NULL,
  ended_at      timestamptz NOT NULL,
  day           date GENERATED ALWAYS AS ((ended_at AT TIME ZONE 'Asia/Taipei')::date) STORED
);

CREATE TABLE match_players (
  match_id  uuid NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
  seat      smallint NOT NULL CHECK (seat BETWEEN 0 AND 3),
  player_id uuid REFERENCES players(id),          -- bot 為 NULL
  score     bigint NOT NULL,
  chips     bigint NOT NULL CHECK (chips >= 0),
  wagered   bigint NOT NULL,
  paid_out  bigint NOT NULL,
  -- 局的日期（台北），寫入時從 matches.day 複製：排行榜只掃當天的座位，成本不隨歷史總量成長。
  -- 一局寫入後不再修改，所以不會跟 matches.day 脫鉤。
  day       date NOT NULL,
  PRIMARY KEY (match_id, seat)
);

CREATE TABLE replays (
  match_id uuid PRIMARY KEY REFERENCES matches(id) ON DELETE CASCADE,
  log      bytea NOT NULL,                         -- ReplayLog（protobuf），TOAST 自動壓縮
  result   bytea NOT NULL                          -- RoundResult（protobuf），GET /v1/replays 一併回傳
);

-- 每日排行榜：當天真人座位依 (player_id, score) 排好，彙總時只讀這一段索引。
CREATE INDEX match_players_day_idx ON match_players (day, player_id, score) WHERE player_id IS NOT NULL;

-- +goose Down
DROP TABLE replays;
DROP TABLE match_players;
DROP TABLE matches;
DROP TABLE players;
