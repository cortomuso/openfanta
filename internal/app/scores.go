package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/openfanta/openfanta/internal/settings"
	"github.com/openfanta/openfanta/internal/store/db"
)

// Score is the current score of a player in a fixture.
type Score = db.CurrentScore

// Scores are current scores under one ruleset and voto source.
type Scores struct {
	SettingsSha256 string
	VotoSource     string
	Rows           []Score
}

// scores reads current scores under the ruleset in use, after check has found what they belong to.
func (a *App) scores(ctx context.Context, c Caller, vs *string, check func(*db.Queries) error,
	list func(q *db.Queries, rs, vs string) ([]Score, error)) (Scores, error) {
	out := Scores{SettingsSha256: settings.Classic().SHA256, VotoSource: votoSource(vs)}
	err := a.read(ctx, c, func(q *db.Queries) error {
		if err := check(q); err != nil {
			return err
		}
		var err error
		out.Rows, err = list(q, out.SettingsSha256, out.VotoSource)
		return err
	})
	return out, err
}

// MatchdayScores returns the scores of every player in a matchday.
func (a *App) MatchdayScores(ctx context.Context, c Caller, season uuid.UUID, number int, vs *string) (Scores, error) {
	return a.scores(ctx, c, vs, func(q *db.Queries) error {
		exists, err := q.MatchdayExists(ctx, db.MatchdayExistsParams{SeasonID: season, Number: int32(number)})
		if err == nil && !exists {
			return notFound("matchday %d of season %s not found", number, season)
		}
		return err
	}, func(q *db.Queries, rs, vs string) ([]Score, error) {
		return q.MatchdayScores(ctx, db.MatchdayScoresParams{SeasonID: season, Matchday: int32(number), SettingsSha256: rs, VotoSource: vs})
	})
}

// PlayerSeasonScores returns a player's scores over a season.
func (a *App) PlayerSeasonScores(ctx context.Context, c Caller, player, season uuid.UUID, vs *string) (Scores, error) {
	return a.scores(ctx, c, vs, func(q *db.Queries) error {
		if _, err := q.GetSeason(ctx, season); err != nil {
			return found(err, "season %s not found", season)
		}
		_, err := q.GetPlayer(ctx, player)
		return found(err, "player %s not found", player)
	}, func(q *db.Queries, rs, vs string) ([]Score, error) {
		return q.PlayerSeasonScores(ctx, db.PlayerSeasonScoresParams{SeasonID: season, PlayerID: player, SettingsSha256: rs, VotoSource: vs})
	})
}

// FixtureScores returns the scores of every player in a fixture.
func (a *App) FixtureScores(ctx context.Context, c Caller, fixture uuid.UUID, vs *string) (Scores, error) {
	return a.scores(ctx, c, vs, func(q *db.Queries) error {
		_, err := q.GetFixture(ctx, fixture)
		return found(err, "fixture %s not found", fixture)
	}, func(q *db.Queries, rs, vs string) ([]Score, error) {
		return q.FixtureScores(ctx, db.FixtureScoresParams{FixtureID: fixture, SettingsSha256: rs, VotoSource: vs})
	})
}
