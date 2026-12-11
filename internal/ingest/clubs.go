package ingest

import (
	"slices"
	"sort"
	"time"

	"github.com/openfanta/openfanta/internal/provider"
)

// clubPeriod is a stretch of a season a player spent at one team. From is nil when it starts with
// the season, Until when it lasts to its end.
type clubPeriod struct {
	Team        string
	From, Until *time.Time
}

// clubPeriods places a player at the teams whose season squad had them, from their transfers:
// the club at the start of the season is where the last earlier move took them, and every move
// within the season opens a new period. Time at other teams (a loan abroad) leaves a gap.
//
// ok is false when the transfers do not put the player at every one of those teams, so the
// squads cannot be dated. atEnd reports whether the player was still at one of them when the
// season ended.
func clubPeriods(squadTeams []string, transfers []provider.Transfer, start, end time.Time) (periods []clubPeriod, atEnd, ok bool) {
	moves := slices.Clone(transfers)
	sort.SliceStable(moves, func(i, j int) bool { return moves[i].Date.Before(moves[j].Date) })
	inSquad := func(team string) bool { return slices.Contains(squadTeams, team) }

	club := ""
	var from *time.Time
	for _, m := range moves {
		switch {
		case !m.Date.After(start):
			club = m.ToTeamRef
		case !m.Date.After(end) && m.ToTeamRef != club:
			if inSquad(club) {
				periods = append(periods, clubPeriod{Team: club, From: from, Until: &m.Date})
			}
			club, from = m.ToTeamRef, &m.Date
		}
	}
	atEnd = inSquad(club)
	if atEnd {
		periods = append(periods, clubPeriod{Team: club, From: from})
	}
	for _, t := range squadTeams {
		if !slices.ContainsFunc(periods, func(p clubPeriod) bool { return p.Team == t }) {
			return nil, false, false
		}
	}
	return periods, atEnd, true
}
