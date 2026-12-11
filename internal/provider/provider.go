// Package provider defines the contract every upstream football data provider
// implements. Fetching (I/O) and parsing (pure) are separate methods, so raw
// payloads can be stored, cached and re-parsed without touching the network.
package provider

import (
	"context"
	"time"

	"github.com/openfanta/openfanta/internal/domain"
)

// Raw is one upstream response, stored verbatim before parsing.
type Raw struct {
	Key       string // request path, for diagnostics only; storage uses its own keys
	Status    int
	Body      []byte
	FetchedAt time.Time
}

// Provider fetches and parses data from one upstream API.
//
// All refs are the provider's own identifiers, as strings. Parse methods must
// be pure: same Raw in, same result out.
type Provider interface {
	// Name identifies the provider in storage, e.g. "sportmonks".
	Name() string
	// ParserVersion changes whenever parsing can produce different output from
	// the same raw payload, so normalized facts can be told apart.
	ParserVersion() string

	FetchSeason(ctx context.Context, seasonRef string) (Raw, error)
	ParseSeason(r Raw) (Season, error)

	// FetchSchedule fetches the season's matchdays and their fixtures.
	FetchSchedule(ctx context.Context, seasonRef string) (Raw, error)
	ParseSchedule(r Raw) (Schedule, error)

	FetchFixture(ctx context.Context, fixtureRef string) (Raw, error)
	ParseFixture(r Raw) (Fixture, error)

	// FetchSquad fetches the players a team lists in a season: who they are,
	// their role and birth date. A player who moved during the season can be in
	// the squads of two teams.
	FetchSquad(ctx context.Context, seasonRef, teamRef string) (Raw, error)
	ParseSquad(r Raw) (Squad, error)

	// FetchCurrentSquad fetches the players a team has now, which tells where a
	// player who moved plays today and who has left. It only describes the
	// current season.
	FetchCurrentSquad(ctx context.Context, teamRef string) (Raw, error)
	ParseCurrentSquad(r Raw) (CurrentSquad, error)

	// FetchTransfers fetches a player's moves between teams, which date when a
	// player who moved during a season changed club, and whether they had left
	// by its end.
	FetchTransfers(ctx context.Context, playerRef string) (Raw, error)
	ParseTransfers(r Raw) ([]Transfer, error)
}

// Transfer is a completed move of a player between teams, loans and their end
// included. A team ref is empty when the provider names no team (e.g. a career
// that ended).
type Transfer struct {
	FromTeamRef string
	ToTeamRef   string
	Date        time.Time
}

// Squad is the list of players a team has in one season.
type Squad struct {
	Members []SquadMember
}

// SquadMember is one player of a squad. Fields the provider does not give are
// left empty, never guessed.
type SquadMember struct {
	PlayerRef string
	Name      string
	// Role is the player's position in the P/D/C/A catalog; empty when the
	// provider gives none.
	Role      domain.CatalogRole
	BirthYear *int
}

// CurrentSquad is the list of players a team has now.
type CurrentSquad struct {
	Members []CurrentMember
}

// CurrentMember is one player of the current squad.
type CurrentMember struct {
	PlayerRef string
	// Until is when the player's contract with the team ends; nil when the
	// provider gives no end. A player whose contract has ended is not listed.
	Until *time.Time
}

// Season describes a season of a competition.
type Season struct {
	Ref                string
	Name               string // e.g. "2026/2027"
	CompetitionRef     string
	CompetitionName    string
	CompetitionCountry string
	// Current is true while this is the competition's running season; only then
	// does a team's current squad describe it.
	Current bool
	// Start and End are the season's first and last day; nil when the provider
	// gives none.
	Start, End *time.Time
}

// Schedule maps matchday numbers to fixture refs. Matchdays are numbered from 1
// across the whole season, also when the provider splits it into stages.
type Schedule struct {
	Matchdays map[int][]string
}

// Team is a team as named by the provider.
type Team struct {
	Ref  string
	Name string
}

// Fixture is a parsed fixture. Facts uses provider refs as player and team IDs.
type Fixture struct {
	Ref    string
	Final  bool // finished: no further changes expected except corrections
	Status string
	// Exception is set when the match was postponed or suspended.
	Exception domain.Exception
	// Period is how far the match has got, from the provider's state.
	Period domain.Period
	// Score is the provider's current score; nil when it gives none.
	Score *domain.Score
	// Outdated is set when the payload lacks data the provider is now asked
	// for, so fetching it again can bring more.
	Outdated bool
	Kickoff  *time.Time
	Home     Team
	Away     Team
	Players  map[string]string // player ref -> name
	Facts    domain.MatchFacts
}
