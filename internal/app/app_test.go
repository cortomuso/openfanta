package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/openfanta/openfanta/internal/app"
	"github.com/openfanta/openfanta/internal/settings"
	"github.com/openfanta/openfanta/internal/store/storetest"
)

var ctx = context.Background()

func TestMissingResourcesAreNotFound(t *testing.T) {
	st, _ := storetest.New(t)
	a, c, id := app.New(st), app.Caller{}, uuid.New()
	cases := map[string]func() error{
		"matchdays": func() error { _, _, err := a.Matchdays(ctx, c, id); return err },
		"runs":      func() error { _, _, err := a.FixtureRuns(ctx, c, id); return err },
		"squad":     func() error { _, err := a.Squad(ctx, c, id, nil); return err },
		"player":    func() error { _, _, err := a.Player(ctx, c, id); return err },
		"stats":     func() error { _, err := a.PlayerSeasonStats(ctx, c, id, id, nil); return err },
		"matchday":  func() error { _, err := a.MatchdayScores(ctx, c, id, 1, nil); return err },
		"player scores": func() error {
			_, err := a.PlayerSeasonScores(ctx, c, id, id, nil)
			return err
		},
		"fixture scores": func() error { _, err := a.FixtureScores(ctx, c, id, nil); return err },
	}
	for name, run := range cases {
		var nf app.NotFoundError
		if err := run(); !errors.As(err, &nf) {
			t.Errorf("%s: err = %v, want NotFoundError", name, err)
		}
	}
}

func TestScoresUseTheClassicRulesetAndDefaultVotoSource(t *testing.T) {
	st, _ := storetest.New(t)
	a := app.New(st)
	seasons, err := a.Seasons(ctx, app.Caller{})
	if err != nil || len(seasons) != 0 {
		t.Fatalf("seasons = %v, %v", seasons, err)
	}
	stats, err := a.PlayerSeasonStats(ctx, app.Caller{}, uuid.New(), uuid.New(), nil)
	var nf app.NotFoundError
	if !errors.As(err, &nf) || nf.Error() == "" {
		t.Fatalf("stats err = %v", err)
	}
	if stats.SettingsSha256 != settings.Classic().SHA256 || stats.VotoSource != app.DefaultVotoSource {
		t.Errorf("ruleset %q, voto source %q", stats.SettingsSha256, stats.VotoSource)
	}
	vs := "openstat"
	if got, _ := a.FixtureScores(ctx, app.Caller{}, uuid.New(), &vs); got.VotoSource != vs {
		t.Errorf("requested voto source = %q", got.VotoSource)
	}
}
