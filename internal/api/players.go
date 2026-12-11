package api

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/google/uuid"

	"github.com/openfanta/openfanta/internal/app"
	"github.com/openfanta/openfanta/internal/domain"
)

// GetPlayer implements StrictServerInterface.
func (s *Server) GetPlayer(ctx context.Context, req GetPlayerRequestObject) (GetPlayerResponseObject, error) {
	p, history, err := s.app.Player(ctx, caller(ctx), req.PlayerId)
	if pr, ok := notFound(err); ok {
		return GetPlayer404ApplicationProblemPlusJSONResponse(pr), nil
	}
	if err != nil {
		return nil, err
	}
	return GetPlayer200JSONResponse(player(p, history)), nil
}

// squadStatus maps a squad entry's listed flag to the API status.
func squadStatus(listed bool) PlayerStatus {
	if listed {
		return Listed
	}
	return NoLongerListed
}

func squadRoles(role *string) []PlayerRole {
	if role == nil {
		return []PlayerRole{}
	}
	return []PlayerRole{PlayerRole(*role)}
}

// player maps the stored profile to the API. Roles, club and status are those of the latest
// season in history (latest first) and stay empty or unknown when no squad named the player:
// nothing is guessed from match data.
func player(p app.Player, history []app.ClubSeason) Player {
	out := Player{Id: p.ID.String(), Name: p.Name, Roles: []PlayerRole{}, Status: Unknown, ClubHistory: make([]ClubSeason, 0, len(history))}
	if p.BirthYear != nil {
		y := int(*p.BirthYear)
		out.BirthYear = &y
	}
	for _, h := range history {
		cs := ClubSeason{Club: Ref{Id: h.ClubID.String(), Name: h.ClubName}, Roles: squadRoles(h.Role), Status: squadStatus(h.Listed)}
		cs.Season.Id, cs.Season.Name = h.SeasonID.String(), h.SeasonName
		out.ClubHistory = append(out.ClubHistory, cs)
	}
	if len(history) > 0 {
		out.Club = &out.ClubHistory[0].Club
		out.Roles = out.ClubHistory[0].Roles
		out.Status = out.ClubHistory[0].Status
	}
	return out
}

// ListPlayers implements StrictServerInterface.
func (s *Server) ListPlayers(ctx context.Context, req ListPlayersRequestObject) (ListPlayersResponseObject, error) {
	bad := func(err error) (ListPlayersResponseObject, error) {
		return ListPlayers400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse(badRequest(err))}, nil
	}
	pr := req.Params
	limit := DefaultPageSize
	if pr.Limit != nil {
		limit = *pr.Limit
	}
	if limit < 1 || limit > MaxLimit {
		return bad(fmt.Errorf("limit must be between 1 and %d", MaxLimit))
	}
	if pr.BirthYearFrom != nil && pr.BirthYearTo != nil && *pr.BirthYearFrom > *pr.BirthYearTo {
		return bad(errors.New("birth_year_from is after birth_year_to"))
	}
	sortBy := "name"
	if pr.Sort != nil {
		sortBy = string(*pr.Sort)
	}
	if sortBy != "name" && sortBy != "avg_voto" && sortBy != "avg_fantavoto" {
		return bad(fmt.Errorf("sort %q is not one of name, avg_voto, avg_fantavoto", sortBy))
	}
	if pr.Include != nil && *pr.Include != "stats" {
		return bad(fmt.Errorf("include %q is not stats", *pr.Include))
	}
	q := app.PlayerQuery{Limit: limit + 1, Sort: sortBy, VotoSource: pr.VotoSource, Club: pr.Club, Season: pr.Season}
	if pr.Q != nil {
		q.Name = *pr.Q
	}
	if pr.Role != nil {
		if !domain.CatalogRole(*pr.Role).Valid() {
			return bad(fmt.Errorf("role %q is not one of P, D, C, A", *pr.Role))
		}
		r := string(*pr.Role)
		q.Role = &r
	}
	if pr.BirthYearFrom != nil {
		v := int32(*pr.BirthYearFrom)
		q.BirthFrom = &v
	}
	if pr.BirthYearTo != nil {
		v := int32(*pr.BirthYearTo)
		q.BirthTo = &v
	}
	if pr.Cursor != nil && *pr.Cursor != "" {
		sortText, name, idText, err := decodeKeyset(*pr.Cursor)
		id, perr := uuid.Parse(idText)
		if err != nil || perr != nil {
			return bad(errBadCursor)
		}
		q.AfterName, q.AfterID = &name, &id
		if sortText != "" {
			v, err := strconv.ParseInt(sortText, 10, 32)
			if err != nil {
				return bad(errBadCursor)
			}
			v32 := int32(v)
			q.AfterSort = &v32
		}
	}
	rows, err := s.app.Players(ctx, caller(ctx), q)
	if err != nil {
		return nil, err
	}
	out := ListPlayers200JSONResponse{Players: make([]PlayerSummary, 0, len(rows))}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		var sortValue *int32
		switch sortBy {
		case "avg_voto":
			sortValue = last.AvgVoto
		case "avg_fantavoto":
			sortValue = last.AvgFantavoto
		}
		sv := ""
		if sortValue != nil {
			sv = strconv.Itoa(int(*sortValue))
		}
		c := encodeKeyset(sv, last.Name, last.ID.String())
		out.NextCursor = &c
	}
	for _, r := range rows {
		ps := PlayerSummary{Id: r.ID.String(), Name: r.Name, Roles: squadRoles(r.Role), Status: Unknown}
		if r.BirthYear != nil {
			y := int(*r.BirthYear)
			ps.BirthYear = &y
		}
		if r.ClubID != nil {
			ps.Club = &Ref{Id: r.ClubID.String(), Name: *r.ClubName}
		}
		if r.Listed != nil {
			ps.Status = squadStatus(*r.Listed)
		}
		if pr.Include != nil && r.SeasonID != nil {
			st := seasonStats(*r.SeasonID, listStats(r))
			ps.Stats = &st
		}
		out.Players = append(out.Players, ps)
	}
	return out, nil
}

// listStats reads the season aggregates of a list row; a player with no scores has none, which
// shows as zeros and null averages.
func listStats(r app.PlayerListItem) app.SeasonStats {
	n := func(v *int32) int32 {
		if v == nil {
			return 0
		}
		return *v
	}
	return app.SeasonStats{
		Appearances: n(r.Appearances), Minutes: n(r.Minutes), GamesWithVoto: n(r.GamesWithVoto),
		AvgVoto: r.AvgVoto, AvgFantavoto: r.AvgFantavoto,
		Goals: n(r.Goals), PenaltiesScored: n(r.PenaltiesScored), PenaltiesMissed: n(r.PenaltiesMissed),
		PenaltiesSaved: n(r.PenaltiesSaved), OwnGoals: n(r.OwnGoals), Assists: n(r.Assists),
		AssistsSetPiece: n(r.AssistsSetPiece), AssistsContribution: n(r.AssistsContribution),
		YellowCards: n(r.YellowCards), SentOff: n(r.SentOff), GoalsConceded: n(r.GoalsConceded),
		CleanSheets: n(r.CleanSheets), DecisiveGoalsWin: n(r.DecisiveGoalsWin),
		DecisiveGoalsDraw: n(r.DecisiveGoalsDraw), PlayerOfTheMatch: n(r.PlayerOfTheMatch),
	}
}

func seasonStats(seasonID uuid.UUID, r app.SeasonStats) SeasonStats {
	out := SeasonStats{
		Appearances: int(r.Appearances), Minutes: int(r.Minutes), GamesWithVoto: int(r.GamesWithVoto),
		AvgVoto: decimal(r.AvgVoto), AvgFantavoto: decimal(r.AvgFantavoto),
		Totals: StatTotals{
			Goals: int(r.Goals), PenaltiesScored: int(r.PenaltiesScored), PenaltiesMissed: int(r.PenaltiesMissed),
			PenaltiesSaved: int(r.PenaltiesSaved), OwnGoals: int(r.OwnGoals), Assists: int(r.Assists),
			AssistsSetPiece: int(r.AssistsSetPiece), AssistsContribution: int(r.AssistsContribution),
			YellowCards: int(r.YellowCards), SentOff: int(r.SentOff), GoalsConceded: int(r.GoalsConceded),
			CleanSheets: int(r.CleanSheets), DecisiveGoalsWin: int(r.DecisiveGoalsWin),
			DecisiveGoalsDraw: int(r.DecisiveGoalsDraw), PlayerOfTheMatch: int(r.PlayerOfTheMatch),
		},
	}
	out.Season.Id = seasonID.String()
	return out
}

// GetPlayerSeasonStats implements StrictServerInterface.
func (s *Server) GetPlayerSeasonStats(ctx context.Context, req GetPlayerSeasonStatsRequestObject) (GetPlayerSeasonStatsResponseObject, error) {
	ps, err := s.app.PlayerSeasonStats(ctx, caller(ctx), req.PlayerId, req.SeasonId, req.Params.VotoSource)
	if p, ok := notFound(err); ok {
		return GetPlayerSeasonStats404ApplicationProblemPlusJSONResponse(p), nil
	}
	if err != nil {
		return nil, err
	}
	return GetPlayerSeasonStats200JSONResponse{
		Player: Ref{Id: ps.Player.ID.String(), Name: ps.Player.Name}, SettingsSha256: ps.SettingsSha256, VotoSource: ps.VotoSource,
		Stats: seasonStats(req.SeasonId, ps.Stats),
	}, nil
}
