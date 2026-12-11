# Sportmonks test fixtures

**These payloads are synthetic.** They follow the documented Sportmonks Football API v3
response shape (field names, type IDs, includes), but they were written by hand because
no API token was available when the parser was built. Team and player names are invented.

| File | Request it stands for |
|---|---|
| `season_777.json` | `GET /seasons/777?include=league.country` |
| `schedule_777.json` | `GET /schedules/seasons/777` |
| `fixture_5001_ft.json` | `GET /fixtures/5001?include=participants;lineups.details;events;state;scores` (finished) |
| `fixture_5001_live.json` | The same fixture while in play |
| `fixture_5003_postponed.json` | A postponed fixture, shaped like a real one: empty `scores`, `lineups` and `events`, no winner or position on the participants |
| `squad_777_100.json`, `squad_777_200.json` | `GET /squads/seasons/777/teams/{100,200}?include=player` (fields as the live endpoint returns them: no start or end dates; invented players) |
| `current_squad_100.json`, `current_squad_200.json` | `GET /squads/teams/{100,200}`, the current squad with the contract `end` (invented players) |
| `transfers_1002.json` | `GET /transfers/players/1002`: a loan out, an earlier free transfer, an uncompleted transfer and a career end with no team, out of date order (invented) |
| `fixture_5001_ft.golden.json` | Expected `ParseFixture` output; regenerate with `go test ./internal/provider/sportmonks -update` |

The finished fixture deliberately covers: a goal with an assist, a scored penalty, a missed
penalty, a saved penalty (`sub_type_id` 1509), an own goal, substitutions (where `player_id`
is the player coming on), a goalkeeper change, a yellow card, a second yellow, a straight red,
a card shown to a coach, a goal rescinded by VAR, events listed out of order, and a rating
given as a string.

Do not commit real Sportmonks responses: the data belongs to Sportmonks, not to this AGPL
project. When real data shows a shape these files miss (for example, real payloads put a coach's
person ID in `player_id` on a card event), reproduce the shape here with invented IDs and names.
To check the parser against real data locally, ingest a matchday and re-run it offline with
`openfanta recompute --reparse`; raw responses stay in your own `raw_payloads` table.
Never commit an API token (CI runs gitleaks; `make secrets` runs it locally).
