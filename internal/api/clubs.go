package api

import (
	"context"

	"github.com/openfanta/openfanta/internal/app"
)

// ListClubs implements StrictServerInterface.
func (s *Server) ListClubs(ctx context.Context, req ListClubsRequestObject) (ListClubsResponseObject, error) {
	rows, err := s.app.Clubs(ctx, caller(ctx))
	if err != nil {
		return nil, err
	}
	page, next, err := paginate(rows, func(r app.Club) string { return r.ID.String() }, req.Params.Limit, req.Params.Cursor)
	if err != nil {
		return ListClubs400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse(badRequest(err))}, nil
	}
	out := ListClubs200JSONResponse{Clubs: make([]Ref, 0, len(page)), NextCursor: nextCursor(next)}
	for _, r := range page {
		out.Clubs = append(out.Clubs, Ref{Id: r.ID.String(), Name: r.Name})
	}
	return out, nil
}

// ListClubPlayers implements StrictServerInterface.
func (s *Server) ListClubPlayers(ctx context.Context, req ListClubPlayersRequestObject) (ListClubPlayersResponseObject, error) {
	sq, err := s.app.Squad(ctx, caller(ctx), req.ClubId, req.Params.Season)
	if p, ok := notFound(err); ok {
		return ListClubPlayers404ApplicationProblemPlusJSONResponse(p), nil
	}
	if err != nil {
		return nil, err
	}
	out := ListClubPlayers200JSONResponse{Club: Ref{Id: sq.Club.ID.String(), Name: sq.Club.Name}, Players: []SquadPlayer{}}
	if sq.Season == nil {
		return out, nil
	}
	sv := season(*sq.Season)
	out.Season = &sv
	page, next, err := paginate(sq.Players, func(r app.SquadPlayer) string { return r.PlayerID.String() }, req.Params.Limit, req.Params.Cursor)
	if err != nil {
		return ListClubPlayers400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse(badRequest(err))}, nil
	}
	out.NextCursor = nextCursor(next)
	for _, r := range page {
		sp := SquadPlayer{Player: Ref{Id: r.PlayerID.String(), Name: r.PlayerName}, Roles: squadRoles(r.Role), Status: squadStatus(r.Listed)}
		if r.BirthYear != nil {
			y := int(*r.BirthYear)
			sp.BirthYear = &y
		}
		out.Players = append(out.Players, sp)
	}
	return out, nil
}
