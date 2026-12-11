-- +goose Up
-- The stretches of a season a player spent at each club, in order, dated from their transfers.
-- A player whose moves are unknown has one row with no dates: the season's club.
CREATE TABLE player_season_clubs (
    season_id uuid     NOT NULL,
    player_id uuid     NOT NULL,
    seq       smallint NOT NULL CHECK (seq >= 0),
    team_id   uuid     NOT NULL REFERENCES teams(id),
    since     date,
    until     date,
    PRIMARY KEY (season_id, player_id, seq),
    FOREIGN KEY (season_id, player_id) REFERENCES player_seasons (season_id, player_id) ON DELETE CASCADE,
    CHECK (since IS NULL OR until IS NULL OR since <= until)
);

INSERT INTO player_season_clubs (season_id, player_id, seq, team_id)
SELECT season_id, player_id, 0, team_id FROM player_seasons;

-- +goose Down
DROP TABLE player_season_clubs;
