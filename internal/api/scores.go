package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/openfanta/openfanta/internal/app"
	"github.com/openfanta/openfanta/internal/domain"
	"github.com/openfanta/openfanta/internal/engine"
)

// GetMatchdayScores implements StrictServerInterface.
func (s *Server) GetMatchdayScores(ctx context.Context, req GetMatchdayScoresRequestObject) (GetMatchdayScoresResponseObject, error) {
	sc, err := s.app.MatchdayScores(ctx, caller(ctx), req.SeasonId, req.Number, req.Params.VotoSource)
	if p, ok := notFound(err); ok {
		return GetMatchdayScores404ApplicationProblemPlusJSONResponse(p), nil
	}
	if err != nil {
		return nil, err
	}
	list, err := scoreList(sc, req.Params.Limit, req.Params.Cursor)
	if bp := (badPageError{}); errors.As(err, &bp) {
		return GetMatchdayScores400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse(badRequest(bp.error))}, nil
	}
	return GetMatchdayScores200JSONResponse(list), err
}

// GetPlayerSeasonScores implements StrictServerInterface.
func (s *Server) GetPlayerSeasonScores(ctx context.Context, req GetPlayerSeasonScoresRequestObject) (GetPlayerSeasonScoresResponseObject, error) {
	sc, err := s.app.PlayerSeasonScores(ctx, caller(ctx), req.PlayerId, req.SeasonId, req.Params.VotoSource)
	if p, ok := notFound(err); ok {
		return GetPlayerSeasonScores404ApplicationProblemPlusJSONResponse(p), nil
	}
	if err != nil {
		return nil, err
	}
	list, err := scoreList(sc, req.Params.Limit, req.Params.Cursor)
	if bp := (badPageError{}); errors.As(err, &bp) {
		return GetPlayerSeasonScores400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse(badRequest(bp.error))}, nil
	}
	return GetPlayerSeasonScores200JSONResponse(list), err
}

// GetFixtureScores implements StrictServerInterface.
func (s *Server) GetFixtureScores(ctx context.Context, req GetFixtureScoresRequestObject) (GetFixtureScoresResponseObject, error) {
	sc, err := s.app.FixtureScores(ctx, caller(ctx), req.FixtureId, req.Params.VotoSource)
	if p, ok := notFound(err); ok {
		return GetFixtureScores404ApplicationProblemPlusJSONResponse(p), nil
	}
	if err != nil {
		return nil, err
	}
	list, err := scoreList(sc, req.Params.Limit, req.Params.Cursor)
	if bp := (badPageError{}); errors.As(err, &bp) {
		return GetFixtureScores400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse(badRequest(bp.error))}, nil
	}
	return GetFixtureScores200JSONResponse(list), err
}

// badPageError carries a limit or cursor error so handlers answer 400 instead of 500.
type badPageError struct{ error }

func (e badPageError) Unwrap() error { return e.error }

func scoreList(sc app.Scores, limit *int, cursor *string) (ScoreList, error) {
	page, next, err := paginate(sc.Rows, func(r app.Score) string { return r.FixtureID.String() + "/" + r.PlayerID.String() }, limit, cursor)
	if err != nil {
		return ScoreList{}, badPageError{err}
	}
	out := ScoreList{SettingsSha256: sc.SettingsSha256, VotoSource: sc.VotoSource, Scores: make([]Score, 0, len(page)), NextCursor: nextCursor(next)}
	for _, r := range page {
		s, err := score(r)
		if err != nil {
			return ScoreList{}, err
		}
		out.Scores = append(out.Scores, s)
	}
	return out, nil
}

func score(r app.Score) (Score, error) {
	var items []engine.BreakdownItem
	if err := json.Unmarshal(r.Breakdown, &items); err != nil {
		return Score{}, fmt.Errorf("breakdown of run %s: %w", r.RunID, err)
	}
	breakdown := make([]BreakdownItem, 0, len(items))
	for _, it := range items {
		breakdown = append(breakdown, BreakdownItem{Code: string(it.Code), Count: it.Count, Points: it.Points.Fixed2()})
	}
	return Score{
		Player: Ref{Id: r.PlayerID.String(), Name: r.PlayerName}, Team: Ref{Id: r.TeamID.String(), Name: r.TeamName},
		FixtureId: r.FixtureID.String(), Matchday: int(r.Matchday), Role: ScoreRole(r.Role), Minutes: int(r.Minutes),
		Voto: decimal(r.Voto), Fantavoto: decimal(r.Fantavoto), SenzaVoto: r.SenzaVoto, VotoUfficio: r.VotoUfficio,
		Stats: PlayerMatchStats{
			Goals: int(r.Goals), PenaltiesScored: int(r.PenaltiesScored), PenaltiesMissed: int(r.PenaltiesMissed),
			PenaltiesSaved: int(r.PenaltiesSaved), OwnGoals: int(r.OwnGoals), Assists: int(r.Assists),
			YellowCards: int(r.YellowCards), SentOff: r.SentOff, GoalsConceded: int(r.GoalsConceded),
			CleanSheet:      r.CleanSheet,
			AssistsSetPiece: int(r.AssistsSetPiece), AssistsContribution: int(r.AssistsContribution),
			DecisiveGoalsWin: int(r.DecisiveGoalsWin), DecisiveGoalsDraw: int(r.DecisiveGoalsDraw),
			PlayerOfTheMatch: r.PlayerOfTheMatch,
		},
		Breakdown: breakdown,
		Run:       RunRef{Id: r.RunID.String(), SettingsSha256: r.SettingsSha256, VotoSource: r.VotoSource, ComputedAt: r.ComputedAt},
	}, nil
}

func decimal(v *int32) *Decimal {
	if v == nil {
		return nil
	}
	s := domain.Points(*v).Fixed2()
	return &s
}
