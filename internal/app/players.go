package app

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/openfanta/openfanta/internal/settings"
	"github.com/openfanta/openfanta/internal/store/db"
)

// Player returns a player and their club history, latest season first.
func (a *App) Player(ctx context.Context, c Caller, player uuid.UUID) (Player, []ClubSeason, error) {
	var (
		p       Player
		history []ClubSeason
	)
	err := a.read(ctx, c, func(q *db.Queries) error {
		var err error
		if p, err = q.GetPlayer(ctx, player); err != nil {
			return found(err, "player %s not found", player)
		}
		history, err = q.PlayerClubHistory(ctx, player)
		return err
	})
	return p, history, err
}

// PlayerQuery selects a page of the players list. The After fields name the last row of the
// previous page.
type PlayerQuery struct {
	Limit              int
	Sort               string // name, avg_voto or avg_fantavoto
	VotoSource         *string
	Name               string // substring, case-insensitive
	Role               *string
	Club, Season       *uuid.UUID
	BirthFrom, BirthTo *int32
	AfterSort          *int32
	AfterName          *string
	AfterID            *uuid.UUID
}

// Players returns up to q.Limit players in the order q.Sort asks for.
func (a *App) Players(ctx context.Context, c Caller, pq PlayerQuery) ([]PlayerListItem, error) {
	arg := db.ListPlayersParams{
		RowLimit: int32(pq.Limit), Sort: pq.Sort,
		SettingsSha256: settings.Classic().SHA256, VotoSource: votoSource(pq.VotoSource),
		Role: pq.Role, ClubID: pq.Club, SeasonID: pq.Season, BirthFrom: pq.BirthFrom, BirthTo: pq.BirthTo,
		AfterSort: pq.AfterSort, AfterName: pq.AfterName, AfterID: pq.AfterID,
	}
	if pq.Name != "" {
		p := likePattern(pq.Name)
		arg.NamePattern = &p
	}
	var out []PlayerListItem
	err := a.read(ctx, c, func(q *db.Queries) (err error) {
		out, err = q.ListPlayers(ctx, arg)
		return err
	})
	return out, err
}

// likePattern turns text into a case-insensitive "contains" pattern for ILIKE ... ESCAPE '\'.
func likePattern(text string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(text) + "%"
}

// PlayerSeason is a player's aggregates over one season under one ruleset and voto source.
type PlayerSeason struct {
	Player         Player
	SettingsSha256 string
	VotoSource     string
	Stats          SeasonStats // zeros and null averages when the player has no scores
}

// PlayerSeasonStats returns a player's aggregates over a season.
func (a *App) PlayerSeasonStats(ctx context.Context, c Caller, player, season uuid.UUID, vs *string) (PlayerSeason, error) {
	out := PlayerSeason{SettingsSha256: settings.Classic().SHA256, VotoSource: votoSource(vs)}
	err := a.read(ctx, c, func(q *db.Queries) error {
		if _, err := q.GetSeason(ctx, season); err != nil {
			return found(err, "season %s not found", season)
		}
		var err error
		if out.Player, err = q.GetPlayer(ctx, player); err != nil {
			return found(err, "player %s not found", player)
		}
		out.Stats, err = q.GetPlayerSeasonStats(ctx, db.GetPlayerSeasonStatsParams{
			PlayerID: player, SeasonID: season, SettingsSha256: out.SettingsSha256, VotoSource: out.VotoSource,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	return out, err
}
