package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/openfanta/openfanta/internal/app"
	"github.com/openfanta/openfanta/internal/settings"
	"github.com/openfanta/openfanta/internal/voto"
)

// GetDefaultSettings implements StrictServerInterface.
func (s *Server) GetDefaultSettings(_ context.Context, _ GetDefaultSettingsRequestObject) (GetDefaultSettingsResponseObject, error) {
	d := settings.Classic()
	var body map[string]any
	if err := json.Unmarshal(d.Canonical, &body); err != nil {
		return nil, err
	}
	return GetDefaultSettings200JSONResponse{Sha256: d.SHA256, Body: body}, nil
}

// PutMatchdayExceptions implements StrictServerInterface. Overrides are for
// league admins, and leagues have no authentication or lifecycle yet.
func (s *Server) PutMatchdayExceptions(_ context.Context, _ PutMatchdayExceptionsRequestObject) (PutMatchdayExceptionsResponseObject, error) {
	return PutMatchdayExceptions501ApplicationProblemPlusJSONResponse(problem(http.StatusNotImplemented,
		"overriding the real-match policy needs league authentication and the matchday lifecycle, which are not built yet",
	)), nil
}

// ListVotoSources implements StrictServerInterface.
func (s *Server) ListVotoSources(_ context.Context, _ ListVotoSourcesRequestObject) (ListVotoSourcesResponseObject, error) {
	out := ListVotoSources200JSONResponse{Default: app.DefaultVotoSource}
	for _, src := range voto.Default() {
		out.Sources = append(out.Sources, VotoSource{Name: src.Name(), Version: src.Version(), Description: src.Description()})
	}
	return out, nil
}
