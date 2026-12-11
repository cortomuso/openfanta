package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/openfanta/openfanta/internal/provider/httpx"
	"github.com/openfanta/openfanta/internal/provider/sportmonks"
	"github.com/openfanta/openfanta/internal/provider/sportmonks/smtest"
	"github.com/openfanta/openfanta/internal/settings"
	"github.com/openfanta/openfanta/internal/store"
	"github.com/openfanta/openfanta/internal/store/db"
	"github.com/openfanta/openfanta/internal/store/storetest"
	"github.com/openfanta/openfanta/internal/voto"
)

var ctx = context.Background()

func newService(t *testing.T, st *store.Store, srv *httptest.Server, st2 *settings.Settings) *Service {
	t.Helper()
	hc := httpx.New(nil, nil)
	hc.MaxRetries = 0
	sm := sportmonks.New("token", hc)
	sm.BaseURL = srv.URL
	return &Service{
		Store: st, Provider: sm, Settings: st2, Sources: []voto.Source{voto.NewProviderRating()},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: time.Now,
	}
}

type scoreView struct {
	voto, fanta string
	sv          bool
}

func scores(t *testing.T, st *store.Store, fixture uuid.UUID) map[string]scoreView {
	t.Helper()
	return scoresUnder(t, st, fixture, settings.Classic())
}

func scoresUnder(t *testing.T, st *store.Store, fixture uuid.UUID, set *settings.Settings) map[string]scoreView {
	t.Helper()
	rows, err := st.Queries().FixtureScores(ctx, db.FixtureScoresParams{FixtureID: fixture, SettingsSha256: set.SHA256, VotoSource: "provider-rating"})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]scoreView{}
	for _, r := range rows {
		sv := scoreView{voto: "-", fanta: "-", sv: r.SenzaVoto}
		if r.Voto != nil {
			sv.voto = pointsString(*r.Voto)
		}
		if r.Fantavoto != nil {
			sv.fanta = pointsString(*r.Fantavoto)
		}
		out[r.PlayerName] = sv
	}
	return out
}

func TestIngestMatchdayEndToEnd(t *testing.T) {
	st, _ := storetest.New(t)
	up, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)

	rep, err := svc.IngestMatchday(ctx, "777", 1, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Fixtures) != 2 || rep.Failed() != 1 {
		t.Fatalf("report = %+v", rep)
	}
	var ok FixtureReport
	for _, f := range rep.Fixtures {
		if f.Ref == "5001" {
			ok = f
		} else if f.Err == nil || !httpx.IsStatus(f.Err, 404) {
			t.Errorf("fixture %s should fail with 404, got %v", f.Ref, f.Err)
		}
	}
	if ok.Err != nil || !ok.Final || ok.RunsCreated != 1 || ok.FromCache {
		t.Fatalf("fixture 5001 = %+v", ok)
	}

	// Classic with unrounded provider-rating voti, computed by hand from the fixture:
	got := scores(t, st, ok.ID)
	want := map[string]scoreView{
		"Home Keeper":         {"6.90", "8.90", false},  // penalty saved +3, conceded 1 −1
		"Home Striker":        {"8.10", "12.10", false}, // goal +3, assist +1
		"Home Winger":         {"7.00", "8.00", false},  // assist +1
		"Home Midfielder":     {"5.60", "2.60", false},  // penalty missed −3
		"Home Defender":       {"5.40", "4.40", false},  // red −1
		"Home Super Sub":      {"7.24", "10.24", false}, // goal +3
		"Away Keeper":         {"6.30", "4.30", false},  // conceded 2
		"Away Defender":       {"5.00", "4.00", false},  // second yellow: red only
		"Away Striker":        {"6.25", "6.25", false},  // penalty +3, penalty saved −3
		"Away Winger":         {"6.00", "6.00", false},
		"Away Centre Back":    {"5.50", "3.50", false}, // own goal −2
		"Away Reserve Keeper": {"-", "-", true},        // 10 minutes < 15: s.v.
	}
	if len(got) != len(want) {
		t.Errorf("got %d scored players, want %d: %v", len(got), len(want), got)
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s = %+v, want %+v", name, got[name], w)
		}
	}

	// Second run: the finished fixture comes from the cache, nothing new is computed.
	rep, err = svc.IngestMatchday(ctx, "777", 1, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range rep.Fixtures {
		if f.Ref == "5001" && (!f.FromCache || f.RunsCreated != 0) {
			t.Errorf("re-ingest = %+v", f)
		}
	}
	if n := up.Count("/fixtures/5001"); n != 1 {
		t.Errorf("finished fixture fetched %d times, want 1", n)
	}
	if n := up.Count("/seasons/777") + up.Count("/schedules/seasons/777"); n != 2 {
		t.Errorf("season and schedule fetched %d times, want 2 (cached)", n)
	}
}

func TestCorrectedUpstreamEventCreatesAuditableRun(t *testing.T) {
	st, _ := storetest.New(t)
	up, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)
	rep, err := svc.IngestMatchday(ctx, "777", 1, Options{})
	if err != nil {
		t.Fatal(err)
	}
	id := rep.Fixtures[0].ID
	if rep.Fixtures[0].Ref != "5001" {
		id = rep.Fixtures[1].ID
	}

	// Upstream corrects the first goal: no assist after all.
	b := []byte(smtest.Fixture(t, "fixture_5001_ft.json"))
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	changed := false
	for _, e := range doc["data"].(map[string]any)["events"].([]any) {
		ev := e.(map[string]any)
		if ev["id"] == float64(9001) {
			ev["related_player_id"] = nil
			changed = true
		}
	}
	if !changed {
		t.Fatal("event 9001 not found in the test fixture")
	}
	out, _ := json.Marshal(doc)
	corrected := string(out)
	up.Set("/fixtures/5001", corrected)

	rep, err = svc.IngestMatchday(ctx, "777", 1, Options{Refresh: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range rep.Fixtures {
		if f.Ref == "5001" && f.RunsCreated != 1 {
			t.Fatalf("corrected fixture = %+v", f)
		}
	}
	if got := scores(t, st, id)["Home Winger"]; got.fanta != "7.00" {
		t.Errorf("Home Winger after correction = %+v, want fantavoto 7.00", got)
	}
	runs, err := st.Queries().FixtureRuns(ctx, id)
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs = %d, %v", len(runs), err)
	}
	if runs[1].SupersedesRunID == nil || *runs[1].SupersedesRunID != runs[0].ID || !runs[1].IsCurrent {
		t.Errorf("history = %+v", runs)
	}
}

func TestLiveFixtureIsNotScoredUntilFinal(t *testing.T) {
	st, _ := storetest.New(t)
	up, srv := smtest.New(t)
	ft := smtest.Fixture(t, "fixture_5001_ft.json")
	up.Set("/fixtures/5001", smtest.Fixture(t, "fixture_5001_live.json"))
	svc := newService(t, st, srv, nil)

	result := func(fixtureID uuid.UUID) (string, string) {
		t.Helper()
		row, err := st.Queries().GetFixture(ctx, fixtureID)
		if err != nil {
			t.Fatal(err)
		}
		score := "-"
		if row.HomeScore != nil && row.AwayScore != nil {
			score = strconv.Itoa(int(*row.HomeScore)) + "-" + strconv.Itoa(int(*row.AwayScore))
		}
		return score, row.Period
	}

	rep, _ := svc.IngestMatchday(ctx, "777", 1, Options{})
	var id uuid.UUID
	for _, f := range rep.Fixtures {
		if f.Ref == "5001" && (f.Final || f.RunsCreated != 0 || f.Err != nil) {
			t.Fatalf("live fixture = %+v", f)
		}
		if f.Ref == "5001" {
			id = f.ID
		}
	}
	// The live score and period are stored although nothing is scored yet.
	if score, period := result(id); score != "1-1" || period != "first_half" {
		t.Errorf("live result = %s %s", score, period)
	}
	up.Set("/fixtures/5001", ft)
	rep, _ = svc.IngestMatchday(ctx, "777", 1, Options{})
	for _, f := range rep.Fixtures {
		if f.Ref == "5001" && (!f.Final || f.RunsCreated != 1 || f.FromCache) {
			t.Fatalf("finished fixture = %+v (live payloads must not be cached as final)", f)
		}
	}
	if score, period := result(id); score != "2-2" || period != "finished" {
		t.Errorf("final result = %s %s", score, period)
	}
}

func TestPostponedAndSuspendedFixturesAreRecordedAndNotScored(t *testing.T) {
	for state, want := range map[string]string{"POSTPONED": "postponed", "SUSPENDED": "suspended", "ABANDONED": "suspended"} {
		st, _ := storetest.New(t)
		up, srv := smtest.New(t)
		ft := smtest.Fixture(t, "fixture_5001_ft.json")
		up.Set("/fixtures/5001", strings.Replace(ft, `"developer_name": "FT"`, `"developer_name": "`+state+`"`, 1))
		svc := newService(t, st, srv, nil)

		rep, err := svc.IngestMatchday(ctx, "777", 1, Options{})
		if err != nil {
			t.Fatal(err)
		}
		var fr FixtureReport
		for _, f := range rep.Fixtures {
			if f.Ref == "5001" {
				fr = f
			}
		}
		if fr.Err != nil || fr.Final || fr.RunsCreated != 0 || fr.Status != state {
			t.Fatalf("%s: report = %+v", state, fr)
		}
		row, err := st.Queries().GetFixture(ctx, fr.ID)
		if err != nil || row.Exception != want {
			t.Fatalf("%s: stored exception = %q, %v; want %q", state, row.Exception, err, want)
		}

		// Played after all: the exception clears and the match is scored.
		up.Set("/fixtures/5001", ft)
		rep, _ = svc.IngestMatchday(ctx, "777", 1, Options{})
		if row, _ = st.Queries().GetFixture(ctx, fr.ID); row.Exception != "" {
			t.Errorf("%s: exception after the match was played = %q", state, row.Exception)
		}
	}
}

func TestRecomputeWithNewRuleSetVersion(t *testing.T) {
	st, _ := storetest.New(t)
	_, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)
	if _, err := svc.IngestMatchday(ctx, "777", 1, Options{}); err != nil {
		t.Fatal(err)
	}

	// Nothing changed: recompute and reparse create no runs.
	for _, reparse := range []bool{false, true} {
		rep, err := svc.Recompute(ctx, RecomputeOptions{Reparse: reparse})
		if err != nil || len(rep.Fixtures) != 1 || rep.Fixtures[0].RunsCreated != 0 || rep.Failed() != 0 {
			t.Fatalf("reparse=%v: %+v, %v", reparse, rep, err)
		}
	}

	// Scoring under different settings (a bigger goal bonus) adds a run under
	// the new hash and leaves the Classic run current.
	bumped, err := settings.Parse([]byte(strings.Replace(string(settings.Classic().Canonical), `"goal":300`, `"goal":350`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	svc = newService(t, st, srv, bumped)
	rep, err := svc.Recompute(ctx, RecomputeOptions{Reason: "goal 3.5"})
	if err != nil || rep.Fixtures[0].RunsCreated != 1 {
		t.Fatalf("recompute = %+v, %v", rep, err)
	}
	id := rep.Fixtures[0].ID
	if got := scoresUnder(t, st, id, bumped)["Home Striker"]; got.fanta != "12.60" {
		t.Errorf("Home Striker under bumped settings = %+v", got)
	}
	if got := scores(t, st, id)["Home Striker"]; got.fanta == "12.60" {
		t.Errorf("Classic run changed: %+v", got)
	}
	runs, _ := st.Queries().FixtureRuns(ctx, id)
	if len(runs) != 2 || runs[1].SettingsSha256 != bumped.SHA256 || runs[1].Reason != "goal 3.5" || !runs[0].IsCurrent || !runs[1].IsCurrent {
		t.Errorf("runs = %+v", runs)
	}
}

func TestVotoSourceAndRoundingComeFromSettings(t *testing.T) {
	st, _ := storetest.New(t)
	_, srv := smtest.New(t)
	classic := string(settings.Classic().Canonical)
	doc := strings.Replace(classic, `"openfanta.settings/1.0"`, `"openfanta.settings/1.2"`, 1)
	doc = strings.Replace(doc, `"game":"classic"`, `"game":"classic","voto":{"rounding":{"mode":"nearest","step":100}}`, 1)
	whole, err := settings.Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	svc := newService(t, st, srv, whole)
	svc.Sources = nil // every source
	rep, err := svc.IngestMatchday(ctx, "777", 1, Options{})
	if err != nil {
		t.Fatal(err)
	}
	id := rep.Fixtures[0].ID
	if rep.Fixtures[0].RunsCreated != 3 {
		t.Fatalf("report = %+v", rep.Fixtures[0])
	}
	got := scoresUnder(t, st, id, whole)
	for name, want := range map[string]scoreView{
		"Home Striker":     {"8.00", "12.00", false}, // 8.10 -> 8, goal +3, assist +1
		"Home Midfielder":  {"6.00", "3.00", false},  // 5.60 -> 6, penalty missed -3
		"Away Striker":     {"6.00", "6.00", false},  // 6.25 -> 6
		"Home Super Sub":   {"7.00", "10.00", false}, // 7.24 -> 7, goal +3
		"Away Centre Back": {"6.00", "4.00", false},  // 5.50 -> 6 (half away from zero), own goal -2
	} {
		if got[name] != want {
			t.Errorf("%s = %+v, want %+v", name, got[name], want)
		}
	}

	// Every source has its own run under the same settings.
	runs, err := st.Queries().FixtureRuns(ctx, id)
	if err != nil || len(runs) != 3 {
		t.Fatalf("runs = %d, %v", len(runs), err)
	}
	for _, name := range []string{"provider-rating", "openfanta-stat", "average"} {
		rows, err := st.Queries().FixtureScores(ctx, db.FixtureScoresParams{FixtureID: id, SettingsSha256: whole.SHA256, VotoSource: name})
		if err != nil || len(rows) == 0 {
			t.Errorf("%s: %d rows, %v", name, len(rows), err)
		}
	}
	for _, r := range runs {
		if r.VotoSourceVersion == "" {
			t.Errorf("run of %s has no source version", r.VotoSource)
		}
	}
}

func TestEverySourceIsComputedOnceAndRecomputeIsIdempotent(t *testing.T) {
	st, _ := storetest.New(t)
	_, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)
	svc.Sources = nil // every source
	rep, err := svc.IngestMatchday(ctx, "777", 1, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var ok FixtureReport
	for _, f := range rep.Fixtures {
		if f.Ref == "5001" {
			ok = f
		}
	}
	if ok.RunsCreated != 3 || ok.Err != nil {
		t.Fatalf("fixture 5001 = %+v, want 3 runs", ok)
	}
	again, err := svc.Recompute(ctx, RecomputeOptions{})
	if err != nil || again.Fixtures[0].RunsCreated != 0 {
		t.Fatalf("recompute = %+v, %v", again, err)
	}

	// Choosing fewer sources computes fewer, and the others are left alone.
	svc.Sources = []voto.Source{voto.NewProviderRating()}
	if again, err = svc.Recompute(ctx, RecomputeOptions{}); err != nil || again.Fixtures[0].RunsCreated != 0 {
		t.Fatalf("recompute one source = %+v, %v", again, err)
	}
}

func TestUnknownMatchday(t *testing.T) {
	st, _ := storetest.New(t)
	_, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)
	if _, err := svc.IngestMatchday(ctx, "777", 38, Options{}); err == nil {
		t.Fatal("expected an error for a matchday without fixtures")
	}
}

type squadRow struct {
	club, role string
	listed     bool
	birth      *int16
}

// squadRows reads player_seasons by player ref (the provider ref is in the name for test data).
func squadRows(t *testing.T, dbURL string) map[string]squadRow {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	rows, err := conn.Query(ctx, `SELECT p.name, t.name, COALESCE(ps.role, ''), ps.listed, p.birth_year
		FROM player_seasons ps JOIN players p ON p.id = ps.player_id JOIN teams t ON t.id = ps.team_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]squadRow{}
	for rows.Next() {
		var name string
		var r squadRow
		if err := rows.Scan(&name, &r.club, &r.role, &r.listed, &r.birth); err != nil {
			t.Fatal(err)
		}
		got[name] = r
	}
	return got
}

// squadJSON builds a season squad payload in the shape of the Sportmonks squad endpoint.
func squadJSON(rows ...[3]any) string { // player id, position id, name
	var out []string
	for _, r := range rows {
		out = append(out, fmt.Sprintf(`{"player_id":%d,"position_id":%d,"player":{"display_name":%q,"date_of_birth":"1999-01-01"}}`, r[0], r[1], r[2]))
	}
	return `{"data":[` + strings.Join(out, ",") + `]}`
}

func currentJSON(rows ...[2]any) string { // player id, end date or ""
	var out []string
	for _, r := range rows {
		end := "null"
		if r[1] != "" {
			end = fmt.Sprintf("%q", r[1])
		}
		out = append(out, fmt.Sprintf(`{"player_id":%d,"end":%s}`, r[0], end))
	}
	return `{"data":[` + strings.Join(out, ",") + `]}`
}

func TestIngestSquadsStoresClubRoleAndBirthYear(t *testing.T) {
	st, dbURL := storetest.New(t)
	up, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)

	if _, err := svc.IngestSquads(ctx, "777", Options{}); err == nil || !strings.Contains(err.Error(), "ingest a matchday first") {
		t.Fatalf("squads before any fixture: err = %v", err)
	}
	if _, err := svc.IngestMatchday(ctx, "777", 1, Options{}); err != nil {
		t.Fatal(err)
	}
	rep, err := svc.IngestSquads(ctx, "777", Options{})
	if err != nil || rep.Teams != 2 || rep.Players != 8 || len(rep.Failed) != 0 {
		t.Fatalf("report = %+v, err = %v", rep, err)
	}
	got := squadRows(t, dbURL)
	if k := got["Home Keeper"]; k.club != "Home FC" || k.role != "P" || !k.listed || k.birth == nil || *k.birth != 1998 {
		t.Errorf("Home Keeper = %+v", k)
	}
	if d := got["Home Departed"]; d.listed || d.role != "D" || d.club != "Home FC" {
		t.Errorf("Home Departed = %+v: in the season squad but in no current squad", d)
	}
	if m := got["Home Midfielder"]; m.role != "" || m.birth != nil || !m.listed {
		t.Errorf("Home Midfielder = %+v: missing provider data must stay empty", m)
	}

	// A second run inside the cache window does not call the provider again.
	if _, err := svc.IngestSquads(ctx, "777", Options{}); err != nil {
		t.Fatal(err)
	}
	if n := up.Count("/squads/seasons/777/teams/100"); n != 1 {
		t.Errorf("season squad requested %d times, want 1 (cached)", n)
	}
	if n := up.Count("/squads/teams/100"); n != 1 {
		t.Errorf("current squad requested %d times, want 1 (cached)", n)
	}
}

func TestIngestSquadsFollowsAPlayerWhoMoved(t *testing.T) {
	st, dbURL := storetest.New(t)
	up, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)
	if _, err := svc.IngestMatchday(ctx, "777", 1, Options{}); err != nil {
		t.Fatal(err)
	}
	// Mover: in both season squads, now at Away FC. Gone: in both, now nowhere.
	up.Set("/squads/seasons/777/teams/100", squadJSON([3]any{1001, 24, "Home Keeper"}, [3]any{1002, 27, "Home Striker"}, [3]any{1006, 26, "Mover"}, [3]any{1007, 25, "Gone"}))
	up.Set("/squads/seasons/777/teams/200", squadJSON([3]any{2001, 24, "Away Keeper"}, [3]any{1006, 26, "Mover"}, [3]any{1007, 25, "Gone"}))
	// Home Striker's contract ended before today.
	up.Set("/squads/teams/100", currentJSON([2]any{1001, ""}, [2]any{1002, "2020-01-01"}))
	up.Set("/squads/teams/200", currentJSON([2]any{2001, ""}, [2]any{1006, "2030-06-30"}))
	// Only the two movers' transfers are read; Gone's are empty, so Gone stays undated.
	up.Set("/transfers/players/1006", transfersJSON([3]any{400, 100, "2025-07-01"}, [3]any{100, 200, "2027-01-10"}))
	up.Set("/transfers/players/1007", transfersJSON())

	rep, err := svc.IngestSquads(ctx, "777", Options{})
	if err != nil || rep.Players != 5 {
		t.Fatalf("report = %+v, err = %v", rep, err)
	}
	got := squadRows(t, dbURL)
	if m := got["Mover"]; m.club != "Away FC" || !m.listed {
		t.Errorf("Mover = %+v, want Away FC listed (the team that has them now)", m)
	}
	if g := got["Gone"]; g.club != "Home FC" || g.listed {
		t.Errorf("Gone = %+v, want not listed with the first team's club", g)
	}
	if s := got["Home Striker"]; s.listed {
		t.Errorf("Home Striker = %+v, want not listed (contract over)", s)
	}
	if k := got["Home Keeper"]; !k.listed || k.club != "Home FC" {
		t.Errorf("Home Keeper = %+v", k)
	}
	periods := clubPeriodRows(t, dbURL)
	if p := strings.Join(periods["Mover"], "|"); p != "Home FC ..2027-01-10|Away FC 2027-01-10.." {
		t.Errorf("Mover periods = %s", p)
	}
	if p := strings.Join(periods["Gone"], "|"); p != "Home FC .." {
		t.Errorf("Gone periods = %s", p)
	}
	if rep.Dated != 1 || up.Count("/transfers/players/1001") != 0 || up.Count("/transfers/players/1007") != 1 {
		t.Errorf("dated %d; transfers of a player who did not move requested %d times", rep.Dated, up.Count("/transfers/players/1001"))
	}
}

// transfersJSON builds a player's transfers in the shape of the Sportmonks endpoint. Team 0 is
// none (a career that ended).
func transfersJSON(rows ...[3]any) string { // from team, to team, date
	team := func(v any) string {
		if v == 0 {
			return "null"
		}
		return fmt.Sprint(v)
	}
	var out []string
	for _, r := range rows {
		out = append(out, fmt.Sprintf(`{"from_team_id":%s,"to_team_id":%s,"date":%q,"completed":true}`, team(r[0]), team(r[1]), r[2]))
	}
	return `{"data":[` + strings.Join(out, ",") + `]}`
}

// clubPeriodRows reads each player's dated clubs in a season as "Club from..until".
func clubPeriodRows(t *testing.T, dbURL string) map[string][]string {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	rows, err := conn.Query(ctx, `SELECT p.name, t.name, COALESCE(c.since::text, ''), COALESCE(c.until::text, '')
		FROM player_season_clubs c JOIN players p ON p.id = c.player_id JOIN teams t ON t.id = c.team_id
		ORDER BY p.name, c.seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string][]string{}
	for rows.Next() {
		var name, club, from, until string
		if err := rows.Scan(&name, &club, &from, &until); err != nil {
			t.Fatal(err)
		}
		got[name] = append(got[name], club+" "+from+".."+until)
	}
	return got
}

func TestIngestSquadsOfAFinishedSeasonFollowsTransfers(t *testing.T) {
	st, dbURL := storetest.New(t)
	up, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)
	if _, err := svc.IngestMatchday(ctx, "777", 1, Options{}); err != nil {
		t.Fatal(err)
	}
	// Season 777 runs from 2026-08-22 to 2027-05-30. Today's squads say nothing about a season
	// that is over, so they are not even read: every player's transfers are.
	up.Set("/seasons/777", strings.Replace(smtest.Fixture(t, "season_777.json"), `"is_current": true`, `"is_current": false`, 1))
	up.Set("/squads/seasons/777/teams/100", squadJSON([3]any{1001, 24, "Home Keeper"}, [3]any{1006, 26, "Mover"}, [3]any{1008, 25, "Loaned Abroad"}, [3]any{1009, 27, "Broken"}))
	up.Set("/squads/seasons/777/teams/200", squadJSON([3]any{2001, 24, "Away Keeper"}, [3]any{1006, 26, "Mover"}))
	up.Set("/transfers/players/1001", transfersJSON([3]any{400, 100, "2024-07-01"}))
	up.Set("/transfers/players/1006", transfersJSON([3]any{100, 200, "2027-01-20"}, [3]any{400, 100, "2025-07-01"}))
	up.Set("/transfers/players/1008", transfersJSON([3]any{400, 100, "2025-07-01"}, [3]any{100, 300, "2027-01-30"}, [3]any{300, 100, "2027-07-01"}))
	up.Set("/transfers/players/1009", `{`)
	up.Set("/transfers/players/2001", transfersJSON())

	rep, err := svc.IngestSquads(ctx, "777", Options{Refresh: true})
	if err != nil || rep.Players != 5 || rep.Dated != 3 || len(rep.Failed) != 1 || rep.Failed["transfers/1009"] == nil {
		t.Fatalf("report = %+v, err = %v", rep, err)
	}
	got, periods := squadRows(t, dbURL), clubPeriodRows(t, dbURL)
	if m := got["Mover"]; m.club != "Away FC" || !m.listed {
		t.Errorf("Mover = %+v, want Away FC listed (where the season ended)", m)
	}
	if l := got["Loaned Abroad"]; l.club != "Home FC" || l.listed {
		t.Errorf("Loaned Abroad = %+v, want not listed: on loan abroad when the season ended", l)
	}
	for name, want := range map[string][]string{
		"Mover":         {"Home FC ..2027-01-20", "Away FC 2027-01-20.."},
		"Loaned Abroad": {"Home FC ..2027-01-30"},
		"Home Keeper":   {"Home FC .."},
		"Away Keeper":   {"Away FC .."}, // no transfers: undated
		"Broken":        {"Home FC .."}, // transfers failed: undated, reported
	} {
		if strings.Join(periods[name], "|") != strings.Join(want, "|") {
			t.Errorf("%s: periods %v, want %v", name, periods[name], want)
		}
	}
	for _, name := range []string{"Away Keeper", "Broken", "Home Keeper"} {
		if !got[name].listed {
			t.Errorf("%s = %+v, want listed", name, got[name])
		}
	}
	if n := up.Count("/squads/teams/100"); n != 0 {
		t.Errorf("current squad requested %d times for a finished season", n)
	}

	// The history serves one entry per club, latest first; only the last club keeps the status.
	var moverID uuid.UUID
	if err := st.Tx(ctx, func(q *db.Queries) error {
		var err error
		moverID, err = store.Resolve(ctx, q, "sportmonks", "player", "1006")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h, err := st.Queries().PlayerClubHistory(ctx, moverID)
	if err != nil || len(h) != 2 || h[0].ClubName != "Away FC" || !h[0].Listed || h[0].Since == nil ||
		h[1].ClubName != "Home FC" || h[1].Listed || h[1].Until == nil || !h[1].Until.Equal(*h[0].Since) {
		t.Errorf("Mover history = %+v, %v", h, err)
	}
}

func TestIngestSquadsStoresNothingWhenACurrentSquadFails(t *testing.T) {
	st, dbURL := storetest.New(t)
	up, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)
	if _, err := svc.IngestMatchday(ctx, "777", 1, Options{}); err != nil {
		t.Fatal(err)
	}
	up.Set("/squads/teams/200", `{`)
	rep, err := svc.IngestSquads(ctx, "777", Options{})
	if err == nil || rep.Failed["current/200"] == nil {
		t.Fatalf("report = %+v, err = %v", rep, err)
	}
	if n := len(squadRows(t, dbURL)); n != 0 {
		t.Errorf("%d players stored although listed status was unknown", n)
	}
}

func TestIngestSquadsReportsAFailingTeam(t *testing.T) {
	st, _ := storetest.New(t)
	up, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)
	if _, err := svc.IngestMatchday(ctx, "777", 1, Options{}); err != nil {
		t.Fatal(err)
	}
	up.Set("/squads/seasons/777/teams/200", `{`)
	rep, err := svc.IngestSquads(ctx, "777", Options{})
	if err != nil || rep.Teams != 1 || rep.Failed["200"] == nil {
		t.Fatalf("report = %+v, err = %v", rep, err)
	}
}

// A finished fixture stored before scores were requested is fetched again by a
// plain ingest, so its result can be backfilled without refreshing everything.
func TestFinishedFixtureWithoutScoreIsFetchedAgain(t *testing.T) {
	st, _ := storetest.New(t)
	up, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)

	var payload map[string]any
	full := smtest.Fixture(t, "fixture_5001_ft.json")
	if err := json.Unmarshal([]byte(full), &payload); err != nil {
		t.Fatal(err)
	}
	delete(payload["data"].(map[string]any), "scores")
	old, _ := json.Marshal(payload)
	up.Set("/fixtures/5001", string(old))
	rep, err := svc.IngestMatchday(ctx, "777", 1, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	for _, f := range rep.Fixtures {
		if f.Ref == "5001" {
			id = f.ID
		}
	}
	if fx, _ := st.Queries().GetFixture(ctx, id); fx.HomeScore != nil {
		t.Fatalf("payload without scores stored a score: %+v", fx)
	}

	up.Set("/fixtures/5001", full)
	if _, err := svc.IngestMatchday(ctx, "777", 1, Options{}); err != nil {
		t.Fatal(err)
	}
	fx, _ := st.Queries().GetFixture(ctx, id)
	if fx.HomeScore == nil || *fx.HomeScore != 2 || fx.AwayScore == nil || *fx.AwayScore != 2 || fx.Period != "finished" {
		t.Errorf("after a plain ingest: score %v-%v period %q", fx.HomeScore, fx.AwayScore, fx.Period)
	}
	if _, err := svc.IngestMatchday(ctx, "777", 1, Options{}); err != nil {
		t.Fatal(err)
	}
	if n := up.Count("/fixtures/5001"); n != 2 {
		t.Errorf("fixture fetched %d times, want 2: once a score is stored it comes from the cache", n)
	}
}

// A finished fixture the provider gives no score for (scores asked, none
// returned) is cached like any other: fetching it again would bring nothing.
func TestFinishedFixtureWithNoScoreUpstreamIsCached(t *testing.T) {
	st, _ := storetest.New(t)
	up, srv := smtest.New(t)
	svc := newService(t, st, srv, nil)

	var payload map[string]any
	if err := json.Unmarshal([]byte(smtest.Fixture(t, "fixture_5001_ft.json")), &payload); err != nil {
		t.Fatal(err)
	}
	payload["data"].(map[string]any)["scores"] = []any{}
	body, _ := json.Marshal(payload)
	up.Set("/fixtures/5001", string(body))
	for range 2 {
		if _, err := svc.IngestMatchday(ctx, "777", 1, Options{}); err != nil {
			t.Fatal(err)
		}
	}
	if n := up.Count("/fixtures/5001"); n != 1 {
		t.Errorf("fixture fetched %d times, want 1", n)
	}
}

// The shape of a real postponed fixture: no lineups, events or scores.
func TestPostponedFixtureIsStoredWithoutScoring(t *testing.T) {
	st, _ := storetest.New(t)
	up, srv := smtest.New(t)
	up.Set("/fixtures/5003", smtest.Fixture(t, "fixture_5003_postponed.json"))
	svc := newService(t, st, srv, nil)

	rep, err := svc.IngestMatchday(ctx, "777", 2, Options{})
	if err != nil || len(rep.Fixtures) != 1 {
		t.Fatalf("report = %+v, %v", rep, err)
	}
	fr := rep.Fixtures[0]
	if fr.Err != nil || fr.Final || fr.RunsCreated != 0 || fr.Status != "POSTPONED" {
		t.Fatalf("fixture = %+v", fr)
	}
	fx, err := st.Queries().GetFixture(ctx, fr.ID)
	if err != nil || fx.Exception != "postponed" || fx.Period != "" || fx.HomeScore != nil || fx.AwayScore != nil {
		t.Errorf("stored = %+v, %v", fx, err)
	}
}
