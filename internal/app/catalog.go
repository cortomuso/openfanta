package app

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/openfanta/openfanta/internal/store/db"
)

// Read models of the catalog, as the store returns them.
type (
	// Season is a season with its competition.
	Season = db.GetSeasonRow
	// SeasonFixture is a fixture of a season with its teams and result.
	SeasonFixture = db.SeasonFixturesRow
	// Fixture is one fixture with its teams and result.
	Fixture = db.GetFixtureRow
	// Run is one computation run of a fixture.
	Run = db.FixtureRunsRow
	// Club is a real football club.
	Club = db.Team
	// SquadPlayer is a player in a club's season squad.
	SquadPlayer = db.ClubSquadRow
	// Player is a player's profile.
	Player = db.Player
	// ClubSeason is a player's squad entry in one season.
	ClubSeason = db.PlayerClubHistoryRow
	// PlayerListItem is a row of the players list, with season aggregates.
	PlayerListItem = db.ListPlayersRow
	// SeasonStats are a player's aggregates over a season.
	SeasonStats = db.PlayerSeasonStat
)

// Seasons lists every season.
func (a *App) Seasons(ctx context.Context, c Caller) ([]Season, error) {
	var out []Season
	err := a.read(ctx, c, func(q *db.Queries) error {
		rows, err := q.ListSeasons(ctx)
		for _, r := range rows {
			out = append(out, Season(r))
		}
		return err
	})
	return out, err
}

// Matchdays returns a season and its fixtures in matchday order.
func (a *App) Matchdays(ctx context.Context, c Caller, season uuid.UUID) (Season, []SeasonFixture, error) {
	var (
		se       Season
		fixtures []SeasonFixture
	)
	err := a.read(ctx, c, func(q *db.Queries) error {
		var err error
		if se, err = q.GetSeason(ctx, season); err != nil {
			return found(err, "season %s not found", season)
		}
		fixtures, err = q.SeasonFixtures(ctx, season)
		return err
	})
	return se, fixtures, err
}

// FixtureRuns returns a fixture and every computation run of it.
func (a *App) FixtureRuns(ctx context.Context, c Caller, fixture uuid.UUID) (Fixture, []Run, error) {
	var (
		f    Fixture
		runs []Run
	)
	err := a.read(ctx, c, func(q *db.Queries) error {
		var err error
		if f, err = q.GetFixture(ctx, fixture); err != nil {
			return found(err, "fixture %s not found", fixture)
		}
		runs, err = q.FixtureRuns(ctx, fixture)
		return err
	})
	return f, runs, err
}

// Clubs lists every club.
func (a *App) Clubs(ctx context.Context, c Caller) ([]Club, error) {
	var out []Club
	err := a.read(ctx, c, func(q *db.Queries) (err error) {
		out, err = q.ListClubs(ctx)
		return err
	})
	return out, err
}

// ClubSquad is a club's squad in one season. Season is nil for a club without any squad.
type ClubSquad struct {
	Club    Club
	Season  *Season
	Players []SquadPlayer
}

// Squad returns a club's squad in season, or in its latest season with a squad when season is nil.
func (a *App) Squad(ctx context.Context, c Caller, club uuid.UUID, season *uuid.UUID) (ClubSquad, error) {
	var out ClubSquad
	err := a.read(ctx, c, func(q *db.Queries) error {
		var err error
		if out.Club, err = q.GetClub(ctx, club); err != nil {
			return found(err, "club %s not found", club)
		}
		var se Season
		if season != nil {
			if se, err = q.GetSeason(ctx, *season); err != nil {
				return found(err, "season %s not found", *season)
			}
		} else {
			latest, err := q.ClubLatestSeason(ctx, club)
			if errors.Is(err, pgx.ErrNoRows) { // a club without a squad has no season to show
				return nil
			}
			if err != nil {
				return err
			}
			se = Season(latest)
		}
		out.Season = &se
		out.Players, err = q.ClubSquad(ctx, db.ClubSquadParams{TeamID: club, SeasonID: se.ID})
		return err
	})
	return out, err
}
