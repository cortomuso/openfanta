package ingest

import (
	"reflect"
	"testing"
	"time"

	"github.com/openfanta/openfanta/internal/provider"
)

func TestClubPeriods(t *testing.T) {
	day := func(s string) *time.Time { v, _ := time.Parse(time.DateOnly, s); return &v }
	move := func(from, to, date string) provider.Transfer {
		return provider.Transfer{FromTeamRef: from, ToTeamRef: to, Date: *day(date)}
	}
	start, end := *day("2025-08-22"), *day("2026-05-30")
	for _, tc := range []struct {
		name      string
		squads    []string
		transfers []provider.Transfer
		want      []clubPeriod
		atEnd, ok bool
	}{
		{
			name:      "stayed all season",
			squads:    []string{"A"},
			transfers: []provider.Transfer{move("X", "A", "2024-07-01")},
			want:      []clubPeriod{{Team: "A"}}, atEnd: true, ok: true,
		},
		{
			name:   "moved between two squads, out of order",
			squads: []string{"A", "B"},
			transfers: []provider.Transfer{
				move("A", "B", "2026-02-02"), move("X", "A", "2024-07-01"),
			},
			want:  []clubPeriod{{Team: "A", Until: day("2026-02-02")}, {Team: "B", From: day("2026-02-02")}},
			atEnd: true, ok: true,
		},
		{
			name:   "loaned abroad and back",
			squads: []string{"A"},
			transfers: []provider.Transfer{
				move("X", "A", "2025-07-01"), move("A", "Z", "2025-09-01"), move("Z", "A", "2026-01-29"),
			},
			want:  []clubPeriod{{Team: "A", Until: day("2025-09-01")}, {Team: "A", From: day("2026-01-29")}},
			atEnd: true, ok: true,
		},
		{
			name:   "left during the season, back after it ended",
			squads: []string{"A"},
			transfers: []provider.Transfer{
				move("X", "A", "2025-07-01"), move("A", "Z", "2026-01-30"), move("Z", "A", "2026-08-18"),
			},
			want:  []clubPeriod{{Team: "A", Until: day("2026-01-30")}},
			atEnd: false, ok: true,
		},
		{
			name:      "joined during the season",
			squads:    []string{"B"},
			transfers: []provider.Transfer{move("Z", "B", "2026-01-15")},
			want:      []clubPeriod{{Team: "B", From: day("2026-01-15")}}, atEnd: true, ok: true,
		},
		{
			name:      "career ended during the season",
			squads:    []string{"A"},
			transfers: []provider.Transfer{move("X", "A", "2020-07-01"), move("A", "", "2026-03-01")},
			want:      []clubPeriod{{Team: "A", Until: day("2026-03-01")}}, atEnd: false, ok: true,
		},
		{
			name:      "moves on the first and last day",
			squads:    []string{"A", "B"},
			transfers: []provider.Transfer{move("X", "A", "2025-08-22"), move("A", "B", "2026-05-30")},
			want:      []clubPeriod{{Team: "A", Until: day("2026-05-30")}, {Team: "B", From: day("2026-05-30")}},
			atEnd:     true, ok: true,
		},
		{
			name:      "a squad the transfers never mention",
			squads:    []string{"A", "B"},
			transfers: []provider.Transfer{move("Y", "B", "2026-02-02"), move("B", "Y", "2026-06-30")},
		},
		{
			name:   "no transfers",
			squads: []string{"A"},
		},
	} {
		got, atEnd, ok := clubPeriods(tc.squads, tc.transfers, start, end)
		if !reflect.DeepEqual(got, tc.want) || atEnd != tc.atEnd || ok != tc.ok {
			t.Errorf("%s: periods %+v atEnd %v ok %v; want %+v %v %v", tc.name, got, atEnd, ok, tc.want, tc.atEnd, tc.ok)
		}
	}
}
