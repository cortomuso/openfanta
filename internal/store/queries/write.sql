-- name: GetRef :one
SELECT entity_id FROM provider_refs
WHERE provider = $1 AND entity = $2 AND external_id = $3;

-- name: InsertRef :one
-- Returns the winning entity_id, so concurrent inserts agree on one ID.
INSERT INTO provider_refs (provider, entity, external_id, entity_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (provider, entity, external_id) DO UPDATE SET entity_id = provider_refs.entity_id
RETURNING entity_id;

-- name: UpsertCompetition :exec
INSERT INTO competitions (id, name, country) VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, country = EXCLUDED.country;

-- name: UpsertSeason :exec
INSERT INTO seasons (id, competition_id, name) VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name;

-- name: UpsertMatchday :one
INSERT INTO matchdays (id, season_id, number) VALUES ($1, $2, $3)
ON CONFLICT (season_id, number) DO UPDATE SET number = EXCLUDED.number
RETURNING id;

-- name: UpsertTeam :exec
INSERT INTO teams (id, name) VALUES ($1, $2)
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name;

-- name: UpsertPlayer :exec
INSERT INTO players (id, name) VALUES ($1, $2)
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name;

-- name: UpsertFixture :exec
INSERT INTO fixtures (id, matchday_id, home_team_id, away_team_id, kickoff, status, exception, home_score, away_score, period)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (id) DO UPDATE SET
    matchday_id = EXCLUDED.matchday_id, home_team_id = EXCLUDED.home_team_id,
    away_team_id = EXCLUDED.away_team_id, kickoff = EXCLUDED.kickoff, status = EXCLUDED.status,
    exception = EXCLUDED.exception, home_score = EXCLUDED.home_score, away_score = EXCLUDED.away_score,
    period = EXCLUDED.period;

-- name: InsertRawPayload :one
INSERT INTO raw_payloads (provider, request_key, sha256, http_status, body, fetched_at, last_seen_at)
VALUES ($1, $2, $3, $4, $5, $6, $6)
ON CONFLICT (provider, request_key, sha256) DO UPDATE SET last_seen_at = EXCLUDED.last_seen_at
RETURNING id, (xmax = 0)::boolean AS inserted;

-- name: LatestRawPayload :one
SELECT * FROM raw_payloads
WHERE provider = $1 AND request_key = $2
ORDER BY last_seen_at DESC, id DESC
LIMIT 1;

-- name: InsertFixtureFacts :one
INSERT INTO fixture_facts (fixture_id, facts, facts_hash, normalizer, raw_payload_ids, created_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (fixture_id, facts_hash, normalizer) DO UPDATE SET fixture_id = EXCLUDED.fixture_id
RETURNING id;

-- name: LatestFixtureFacts :one
SELECT * FROM fixture_facts WHERE fixture_id = $1 ORDER BY id DESC LIMIT 1;

-- name: LockComputation :exec
-- Serializes run recording per (fixture, settings, voto source) for the transaction.
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(key)::text, 0));

-- name: CurrentRun :one
SELECT r.id, r.input_hash FROM current_runs cr
JOIN computation_runs r ON r.id = cr.run_id
WHERE cr.fixture_id = $1 AND cr.settings_sha256 = $2 AND cr.voto_source = $3;

-- name: InsertRun :exec
INSERT INTO computation_runs (
    id, fixture_id, fixture_facts_id, settings_sha256, voto_source, voto_source_version,
    engine_version, input_hash, supersedes_run_id, reason, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: InsertPlayerScores :copyfrom
INSERT INTO player_scores (
    run_id, player_id, team_id, role, minutes, voto, fantavoto, senza_voto, voto_ufficio, breakdown,
    goals, penalties_scored, penalties_missed, penalties_saved, own_goals, assists,
    yellow_cards, sent_off, goals_conceded, clean_sheet, assists_set_piece, assists_contribution,
    decisive_goals_win, decisive_goals_draw, player_of_the_match
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25);

-- name: SetCurrentRun :exec
INSERT INTO current_runs (fixture_id, settings_sha256, voto_source, run_id) VALUES ($1, $2, $3, $4)
ON CONFLICT (fixture_id, settings_sha256, voto_source) DO UPDATE SET run_id = EXCLUDED.run_id;

-- name: GetRawPayload :one
SELECT * FROM raw_payloads WHERE id = $1;

-- name: FixturesWithFacts :many
-- Fixtures that have normalized facts, optionally limited to one season.
SELECT DISTINCT f.id FROM fixtures f
JOIN fixture_facts ff ON ff.fixture_id = f.id
JOIN matchdays m ON m.id = f.matchday_id
WHERE sqlc.narg(season_id)::uuid IS NULL OR m.season_id = sqlc.narg(season_id)::uuid
ORDER BY f.id;

-- name: FixtureMatchday :one
SELECT matchday_id FROM fixtures WHERE id = $1;

-- name: InsertLeague :exec
INSERT INTO leagues (id, season_id, name, created_at) VALUES ($1, $2, $3, $4);

-- name: CloseMatchday :execrows
UPDATE matchdays SET closed_at = $3
WHERE season_id = $1 AND number = $2 AND closed_at IS NULL;

-- name: LockLeague :one
-- Serializes concurrent settings submissions for one league.
SELECT season_id FROM leagues WHERE id = $1 FOR UPDATE;

-- name: InsertSettingsVersion :one
INSERT INTO settings_versions (
    league_id, seq, canonical_json, sha256, prev_sha256, schema, engine,
    effective_from_matchday, author, reason, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: UpsertPlayerProfile :exec
-- Squad data may name a player the fixtures never did; the birth year is kept when a later
-- payload does not give one.
INSERT INTO players (id, name, birth_year) VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE SET birth_year = COALESCE(EXCLUDED.birth_year, players.birth_year);

-- name: UpsertPlayerSeason :exec
INSERT INTO player_seasons (season_id, player_id, team_id, role, listed) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (season_id, player_id) DO UPDATE SET
    team_id = EXCLUDED.team_id, role = EXCLUDED.role, listed = EXCLUDED.listed;

-- name: DeletePlayerSeasonClubs :exec
DELETE FROM player_season_clubs WHERE season_id = $1 AND player_id = $2;

-- name: InsertPlayerSeasonClub :exec
INSERT INTO player_season_clubs (season_id, player_id, seq, team_id, since, until) VALUES ($1, $2, $3, $4, $5, $6);
