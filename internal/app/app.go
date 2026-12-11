// Package app holds the use cases behind the API. Each one receives the caller's identity and
// runs in a single transaction; handlers map its results and errors to HTTP.
package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/openfanta/openfanta/internal/store/db"
)

// DefaultVotoSource is the voto source used when none is requested.
const DefaultVotoSource = "provider-rating"

// Store is the persistence the use cases need; *store.Store implements it.
type Store interface {
	ReadTx(ctx context.Context, fn func(q *db.Queries) error) error
	Ping(ctx context.Context) error
}

// App runs the use cases.
type App struct {
	st Store
}

// New returns an App on st.
func New(st Store) *App { return &App{st: st} }

// Caller is who makes a request. The zero Caller is anonymous.
type Caller struct {
	User uuid.UUID
}

// NotFoundError reports a missing resource; its message names it.
type NotFoundError struct{ msg string }

func (e NotFoundError) Error() string { return e.msg }

func notFound(format string, args ...any) error {
	return NotFoundError{fmt.Sprintf(format, args...)}
}

// Ready checks that the store answers.
func (a *App) Ready(ctx context.Context) error { return a.st.Ping(ctx) }

// read runs a read-only use case for c.
func (a *App) read(ctx context.Context, _ Caller, fn func(q *db.Queries) error) error {
	return a.st.ReadTx(ctx, fn)
}

// found turns a missing row into a NotFoundError.
func found(err error, format string, args ...any) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(format, args...)
	}
	return err
}

func votoSource(requested *string) string {
	if requested == nil || *requested == "" {
		return DefaultVotoSource
	}
	return *requested
}
