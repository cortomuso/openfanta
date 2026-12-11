package store_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	d "github.com/openfanta/openfanta/internal/domain"
	"github.com/openfanta/openfanta/internal/engine"
	"github.com/openfanta/openfanta/internal/settings"
	"github.com/openfanta/openfanta/internal/store"
	"github.com/openfanta/openfanta/internal/store/db"
	"github.com/openfanta/openfanta/internal/store/storetest"
)

var ctx = context.Background()

func TestRawPayloadsAreAppendOnlyAndDeduplicated(t *testing.T) {
	s, _ := storetest.New(t)
	at := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	p := store.RawPayload{Provider: "fake", RequestKey: "fixtures/1", Status: 200, Body: []byte(`{"a":1}`), FetchedAt: at}

	id1, inserted, err := s.SaveRaw(ctx, p)
	if err != nil || !inserted {
		t.Fatalf("first save: %v inserted=%v", err, inserted)
	}
	p.FetchedAt = at.Add(time.Hour)
	id2, inserted, err := s.SaveRaw(ctx, p)
	if err != nil || inserted || id2 != id1 {
		t.Fatalf("identical save: id %d vs %d, inserted=%v, %v", id2, id1, inserted, err)
	}
	p.Body = []byte(`{"a":2}`)
	p.FetchedAt = at.Add(2 * time.Hour)
	id3, inserted, err := s.SaveRaw(ctx, p)
	if err != nil || !inserted || id3 == id1 {
		t.Fatalf("changed save: %v inserted=%v", err, inserted)
	}

	latest, err := s.LatestRaw(ctx, "fake", "fixtures/1")
	if err != nil || latest.ID != id3 || string(latest.Body) != `{"a": 2}` {
		t.Fatalf("latest = %+v (%s), %v", latest, latest.Body, err)
	}
	if _, err := s.LatestRaw(ctx, "fake", "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestResolveIsStable(t *testing.T) {
	s, _ := storetest.New(t)
	q := s.Queries()
	a, err := store.Resolve(ctx, q, "fake", "player", "42")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := store.Resolve(ctx, q, "fake", "player", "42")
	c, _ := store.Resolve(ctx, q, "fake", "team", "42")
	if a != b || a == c {
		t.Fatalf("a=%s b=%s c=%s", a, b, c)
	}
	if a.Version() != 7 {
		t.Errorf("want UUIDv7, got v%d", a.Version())
	}
}

func TestReadTxRefusesWrites(t *testing.T) {
	s, _ := storetest.New(t)
	err := s.ReadTx(ctx, func(q *db.Queries) error {
		return q.UpsertTeam(ctx, db.UpsertTeamParams{ID: uuid.Must(uuid.NewV7()), Name: "Home"})
	})
	if err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("write in a read transaction: %v", err)
	}
}

// fixture inserts the minimum reference data for one fixture with one player.
func fixture(t *testing.T, s *store.Store) (fixtureID, playerID, teamID uuid.UUID) {
	t.Helper()
	ids := make([]uuid.UUID, 6)
	for i := range ids {
		ids[i] = uuid.Must(uuid.NewV7())
	}
	err := s.Tx(ctx, func(q *db.Queries) error {
		if err := q.UpsertCompetition(ctx, db.UpsertCompetitionParams{ID: ids[0], Name: "Serie A", Country: "Italy"}); err != nil {
			return err
		}
		if err := q.UpsertSeason(ctx, db.UpsertSeasonParams{ID: ids[1], CompetitionID: ids[0], Name: "2026/2027"}); err != nil {
			return err
		}
		md, err := q.UpsertMatchday(ctx, db.UpsertMatchdayParams{ID: ids[2], SeasonID: ids[1], Number: 1})
		if err != nil {
			return err
		}
		if err := q.UpsertTeam(ctx, db.UpsertTeamParams{ID: ids[3], Name: "Home"}); err != nil {
			return err
		}
		if err := q.UpsertPlayer(ctx, db.UpsertPlayerParams{ID: ids[4], Name: "Player"}); err != nil {
			return err
		}
		return q.UpsertFixture(ctx, db.UpsertFixtureParams{ID: ids[5], MatchdayID: md, HomeTeamID: ids[3], AwayTeamID: ids[3], Status: "FT"})
	})
	if err != nil {
		t.Fatal(err)
	}
	return ids[5], ids[4], ids[3]
}

func TestFactsRoundTripAndDedup(t *testing.T) {
	s, _ := storetest.New(t)
	fx, _, _ := fixture(t, s)
	facts := d.MatchFacts{HomeTeam: "h", AwayTeam: "a", Length: 90}
	f1, err := s.SaveFacts(ctx, fx, facts, "fake/1", []int64{})
	if err != nil {
		t.Fatal(err)
	}
	f2, _ := s.SaveFacts(ctx, fx, facts, "fake/1", []int64{})
	if f1.ID != f2.ID {
		t.Errorf("identical facts stored twice: %d, %d", f1.ID, f2.ID)
	}
	facts.Length = 120
	f3, _ := s.SaveFacts(ctx, fx, facts, "fake/1", []int64{})
	latest, err := s.LatestFacts(ctx, fx)
	if err != nil || latest.ID != f3.ID || latest.Facts.Length != 120 {
		t.Fatalf("latest = %+v, %v", latest, err)
	}
	if _, err := s.LatestFacts(ctx, uuid.New()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing facts: %v", err)
	}
}

func TestRecordRunVersioning(t *testing.T) {
	s, _ := storetest.New(t)
	rs := settings.Classic()
	fx, player, team := fixture(t, s)
	facts, _ := s.SaveFacts(ctx, fx, d.MatchFacts{Length: 90}, "fake/1", []int64{})
	voto, fanta := d.Points(600), d.Points(900)
	scores := []engine.Score{{
		Line: d.PlayerLine{Player: d.PlayerID(player.String()), Team: d.TeamID(team.String()), Role: d.RoleOutfield, Minutes: 90, Goals: 1},
		Voto: &voto, Fantavoto: &fanta,
		Breakdown: []engine.BreakdownItem{{Code: engine.Goal, Count: 1, Points: 300}},
	}}
	in := store.RunInput{FixtureID: fx, FactsID: facts.ID, Settings: rs, VotoSource: "fake", InputHash: "h1", Reason: "ingest", Scores: scores}

	run1, created, err := s.RecordRun(ctx, in)
	if err != nil || !created {
		t.Fatalf("first run: %v created=%v", err, created)
	}
	again, created, err := s.RecordRun(ctx, in)
	if err != nil || created || again != run1 {
		t.Fatalf("same input: run %s vs %s created=%v %v", again, run1, created, err)
	}
	in.InputHash, in.Reason = "h2", "corrected event"
	run2, created, err := s.RecordRun(ctx, in)
	if err != nil || !created || run2 == run1 {
		t.Fatalf("changed input: %v created=%v", err, created)
	}

	runs, err := s.Queries().FixtureRuns(ctx, fx)
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs = %d, %v", len(runs), err)
	}
	if runs[1].ID != run2 || runs[1].SupersedesRunID == nil || *runs[1].SupersedesRunID != run1 || !runs[1].IsCurrent || runs[0].IsCurrent {
		t.Errorf("history = %+v", runs)
	}
}

func TestRecordRunConcurrentSameInput(t *testing.T) {
	s, _ := storetest.New(t)
	rs := settings.Classic()
	fx, _, _ := fixture(t, s)
	facts, _ := s.SaveFacts(ctx, fx, d.MatchFacts{Length: 90}, "fake/1", []int64{})
	in := store.RunInput{FixtureID: fx, FactsID: facts.ID, Settings: rs, VotoSource: "fake", InputHash: "same", Reason: "ingest"}

	var wg sync.WaitGroup
	var mu sync.Mutex
	created := 0
	for range 8 {
		wg.Go(func() {
			_, c, err := s.RecordRun(ctx, in)
			if err != nil {
				t.Error(err)
			}
			if c {
				mu.Lock()
				created++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if created != 1 {
		t.Fatalf("created %d runs for identical input, want 1", created)
	}
}

func TestRecordRunRejectsNonUUIDPlayers(t *testing.T) {
	s, _ := storetest.New(t)
	rs := settings.Classic()
	fx, _, team := fixture(t, s)
	facts, _ := s.SaveFacts(ctx, fx, d.MatchFacts{Length: 90}, "fake/1", []int64{})
	in := store.RunInput{FixtureID: fx, FactsID: facts.ID, Settings: rs, VotoSource: "fake", InputHash: "x",
		Scores: []engine.Score{{Line: d.PlayerLine{Player: "not-a-uuid", Team: d.TeamID(team.String())}}}}
	if _, _, err := s.RecordRun(ctx, in); err == nil {
		t.Fatal("expected an error for a non-UUID player")
	}
	if runs, _ := s.Queries().FixtureRuns(ctx, fx); len(runs) != 0 {
		t.Fatal("failed run must roll back entirely")
	}
}

func TestRunsAreKeptPerSettingsHash(t *testing.T) {
	s, _ := storetest.New(t)
	fx, _, _ := fixture(t, s)
	facts, _ := s.SaveFacts(ctx, fx, d.MatchFacts{Length: 90}, "fake/1", []int64{})
	classic := settings.Classic()
	other, err := settings.Parse([]byte(strings.Replace(string(classic.Canonical), `"goal":300`, `"goal":350`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	var runs []uuid.UUID
	for _, st := range []*settings.Settings{classic, other} {
		run, created, err := s.RecordRun(ctx, store.RunInput{
			FixtureID: fx, FactsID: facts.ID, Settings: st, VotoSource: "fake", InputHash: "same", Reason: "ingest",
		})
		if err != nil || !created {
			t.Fatalf("%s: created=%v %v", st.SHA256, created, err)
		}
		runs = append(runs, run)
	}
	rows, err := s.Queries().FixtureRuns(ctx, fx)
	if err != nil || len(rows) != 2 {
		t.Fatalf("runs = %d, %v", len(rows), err)
	}
	for i, r := range rows {
		if !r.IsCurrent || r.SettingsSha256 == "" || r.ID != runs[i] || r.SupersedesRunID != nil {
			t.Errorf("run %d: %+v", i, r)
		}
	}
}

func TestPlayerSeasonStatsAverageOverMatchdays(t *testing.T) {
	s, _ := storetest.New(t)
	rs := settings.Classic()
	fx, player, team := fixture(t, s)
	first, err := s.Queries().GetFixture(ctx, fx)
	if err != nil {
		t.Fatal(err)
	}
	season := first.SeasonID
	p := func(v d.Points) *d.Points { return &v }
	games := []struct {
		minutes         int
		voto, fantavoto *d.Points
	}{
		{90, p(600), p(900)},
		{30, p(649), p(649)},
		{10, nil, nil}, // senza voto: an appearance without a voto
		{0, nil, nil},  // on the bench
	}
	for i, g := range games {
		id := fx
		if i > 0 {
			id = uuid.Must(uuid.NewV7())
			err := s.Tx(ctx, func(q *db.Queries) error {
				md, err := q.UpsertMatchday(ctx, db.UpsertMatchdayParams{ID: uuid.Must(uuid.NewV7()), SeasonID: season, Number: int32(i + 1)})
				if err != nil {
					return err
				}
				return q.UpsertFixture(ctx, db.UpsertFixtureParams{ID: id, MatchdayID: md, HomeTeamID: team, AwayTeamID: team, Status: "FT"})
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		facts, _ := s.SaveFacts(ctx, id, d.MatchFacts{Length: 90}, "fake/1", []int64{})
		_, _, err := s.RecordRun(ctx, store.RunInput{
			FixtureID: id, FactsID: facts.ID, Settings: rs, VotoSource: "fake", InputHash: "h", Reason: "ingest",
			Scores: []engine.Score{{
				Line: d.PlayerLine{Player: d.PlayerID(player.String()), Team: d.TeamID(team.String()), Role: d.RoleOutfield, Minutes: g.minutes},
				Voto: g.voto, Fantavoto: g.fantavoto, SenzaVoto: g.voto == nil && g.minutes > 0,
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	st, err := s.Queries().GetPlayerSeasonStats(ctx, db.GetPlayerSeasonStatsParams{
		PlayerID: player, SeasonID: season, SettingsSha256: rs.SHA256, VotoSource: "fake",
	})
	if err != nil {
		t.Fatal(err)
	}
	// (600+649)/2 = 624.5 and (900+649)/2 = 774.5 round half away from zero;
	// games without a voto count as appearances but not in the averages.
	if st.AvgVoto == nil || *st.AvgVoto != 625 || st.AvgFantavoto == nil || *st.AvgFantavoto != 775 {
		t.Errorf("averages = %v %v, want 625 775", st.AvgVoto, st.AvgFantavoto)
	}
	if st.GamesWithVoto != 2 || st.Appearances != 3 || st.Minutes != 130 {
		t.Errorf("games with voto %d, appearances %d, minutes %d; want 2, 3, 130", st.GamesWithVoto, st.Appearances, st.Minutes)
	}
}
