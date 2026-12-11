package api

import (
	"context"

	"github.com/openfanta/openfanta/internal/app"
)

// ListSeasons implements StrictServerInterface.
func (s *Server) ListSeasons(ctx context.Context, req ListSeasonsRequestObject) (ListSeasonsResponseObject, error) {
	rows, err := s.app.Seasons(ctx, caller(ctx))
	if err != nil {
		return nil, err
	}
	page, next, err := paginate(rows, func(r app.Season) string { return r.ID.String() }, req.Params.Limit, req.Params.Cursor)
	if err != nil {
		return ListSeasons400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse(badRequest(err))}, nil
	}
	out := ListSeasons200JSONResponse{Seasons: make([]Season, 0, len(page)), NextCursor: nextCursor(next)}
	for _, r := range page {
		out.Seasons = append(out.Seasons, season(r))
	}
	return out, nil
}

// nextCursor maps the "" of a last page to an absent field.
func nextCursor(c string) *NextCursor {
	if c == "" {
		return nil
	}
	return &c
}

func season(r app.Season) Season {
	s := Season{Id: r.ID.String(), Name: r.Name}
	s.Competition.Id, s.Competition.Name, s.Competition.Country = r.CompetitionID.String(), r.CompetitionName, r.CompetitionCountry
	return s
}

// exception maps a stored exception to the API field; nil for a normal match.
func exception(e string) *FixtureException {
	if e == "" {
		return nil
	}
	v := FixtureException(e)
	return &v
}

// setResult fills the real result of a fixture: the score only when the provider gave one,
// the period only when its status maps to one.
func setResult(f *Fixture, home, away *int16, period string) {
	if home != nil && away != nil {
		f.Score = &struct {
			Away int `json:"away"`
			Home int `json:"home"`
		}{Away: int(*away), Home: int(*home)}
	}
	if period != "" {
		p := FixturePeriod(period)
		f.Period = &p
	}
}

// ListMatchdays implements StrictServerInterface.
func (s *Server) ListMatchdays(ctx context.Context, req ListMatchdaysRequestObject) (ListMatchdaysResponseObject, error) {
	se, rows, err := s.app.Matchdays(ctx, caller(ctx), req.SeasonId)
	if p, ok := notFound(err); ok {
		return ListMatchdays404ApplicationProblemPlusJSONResponse(p), nil
	}
	if err != nil {
		return nil, err
	}
	out := ListMatchdays200JSONResponse{Season: season(se), Matchdays: []Matchday{}}
	for _, r := range rows {
		n := int(r.Matchday)
		if len(out.Matchdays) == 0 || out.Matchdays[len(out.Matchdays)-1].Number != n {
			out.Matchdays = append(out.Matchdays, Matchday{Number: n, Fixtures: []Fixture{}})
		}
		md := &out.Matchdays[len(out.Matchdays)-1]
		fx := Fixture{
			Id: r.ID.String(), Matchday: n, Kickoff: r.Kickoff, Status: r.Status, Exception: exception(r.Exception),
			Home: Ref{Id: r.HomeID.String(), Name: r.HomeName}, Away: Ref{Id: r.AwayID.String(), Name: r.AwayName},
		}
		setResult(&fx, r.HomeScore, r.AwayScore, r.Period)
		md.Fixtures = append(md.Fixtures, fx)
	}
	return out, nil
}

// GetFixtureRuns implements StrictServerInterface.
func (s *Server) GetFixtureRuns(ctx context.Context, req GetFixtureRunsRequestObject) (GetFixtureRunsResponseObject, error) {
	f, rows, err := s.app.FixtureRuns(ctx, caller(ctx), req.FixtureId)
	if p, ok := notFound(err); ok {
		return GetFixtureRuns404ApplicationProblemPlusJSONResponse(p), nil
	}
	if err != nil {
		return nil, err
	}
	out := GetFixtureRuns200JSONResponse{
		Fixture: Fixture{
			Id: f.ID.String(), Matchday: int(f.Matchday), Kickoff: f.Kickoff, Status: f.Status, Exception: exception(f.Exception),
			Home: Ref{Id: f.HomeID.String(), Name: f.HomeName}, Away: Ref{Id: f.AwayID.String(), Name: f.AwayName},
		},
		Runs: make([]Run, 0, len(rows)),
	}
	setResult(&out.Fixture, f.HomeScore, f.AwayScore, f.Period)
	for _, r := range rows {
		run := Run{
			Id: r.ID.String(), SettingsSha256: r.SettingsSha256, VotoSource: r.VotoSource,
			EngineVersion: r.EngineVersion, InputHash: r.InputHash, Reason: r.Reason, CreatedAt: r.CreatedAt, Current: r.IsCurrent,
		}
		if r.SupersedesRunID != nil {
			id := r.SupersedesRunID.String()
			run.Supersedes = &id
		}
		out.Runs = append(out.Runs, run)
	}
	return out, nil
}
