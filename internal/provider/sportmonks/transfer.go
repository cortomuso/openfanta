package sportmonks

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/openfanta/openfanta/internal/provider"
)

// FetchTransfers implements provider.Provider.
func (c *Client) FetchTransfers(ctx context.Context, playerRef string) (provider.Raw, error) {
	return c.get(ctx, "transfers/players/"+url.PathEscape(playerRef), url.Values{"per_page": {"50"}})
}

// ParseTransfers parses GET /transfers/players/{id}. Transfers that are not completed (rumours,
// agreements) are left out.
func ParseTransfers(r provider.Raw) ([]provider.Transfer, error) {
	rows, err := decode[[]struct {
		FromTeamID *id    `json:"from_team_id"`
		ToTeamID   *id    `json:"to_team_id"`
		Date       string `json:"date"`
		Completed  bool   `json:"completed"`
	}](r)
	if err != nil {
		return nil, err
	}
	out := []provider.Transfer{}
	for _, row := range rows {
		if !row.Completed {
			continue
		}
		d, err := time.Parse(time.DateOnly, row.Date)
		if err != nil {
			return nil, fmt.Errorf("%w (%s): transfer date %q: %w", ErrParse, r.Key, row.Date, err)
		}
		t := provider.Transfer{Date: d}
		if row.FromTeamID != nil {
			t.FromTeamRef = row.FromTeamID.String()
		}
		if row.ToTeamID != nil {
			t.ToTeamRef = row.ToTeamID.String()
		}
		out = append(out, t)
	}
	return out, nil
}

// ParseTransfers implements provider.Provider.
func (c *Client) ParseTransfers(r provider.Raw) ([]provider.Transfer, error) {
	return ParseTransfers(r)
}

// optionalDate parses a YYYY-MM-DD date; empty means none.
func optionalDate(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
