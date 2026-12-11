package app

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/openfanta/openfanta/internal/store/db"
)

// ErrUnauthenticated is returned to an anonymous caller of a use case that needs a user.
var ErrUnauthenticated = errors.New("authentication required")

// maxDisplayName bounds the name taken from a token, in characters.
const maxDisplayName = 100

// User is a signed-in person.
type User = db.User

// Identity is a person as a verified token names them.
type Identity struct {
	Issuer, Subject, Name string
}

// SignIn returns the caller an identity stands for, adding the user on first sign-in.
func (a *App) SignIn(ctx context.Context, id Identity) (Caller, error) {
	var u User
	err := a.read(ctx, Caller{}, func(q *db.Queries) (err error) {
		u, err = q.UserByIdentity(ctx, db.UserByIdentityParams{Issuer: id.Issuer, Subject: id.Subject})
		return err
	})
	if err == nil {
		return Caller{User: u.ID}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Caller{}, err
	}
	fresh, err := uuid.NewV7()
	if err != nil {
		return Caller{}, err
	}
	err = a.st.Tx(ctx, func(q *db.Queries) error {
		err := q.InsertUser(ctx, db.InsertUserParams{
			ID: fresh, Issuer: id.Issuer, Subject: id.Subject, DisplayName: displayName(id.Name), CreatedAt: a.now(),
		})
		if err != nil {
			return err
		}
		// A concurrent first sign-in may have inserted the row first.
		u, err = q.UserByIdentity(ctx, db.UserByIdentityParams{Issuer: id.Issuer, Subject: id.Subject})
		return err
	})
	return Caller{User: u.ID}, err
}

// displayName trims a token's name to something showable; nil when nothing is left.
func displayName(name string) *string {
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) > maxDisplayName {
		name = string([]rune(name)[:maxDisplayName])
	}
	if name == "" {
		return nil
	}
	return &name
}

// Me returns the caller's own user.
func (a *App) Me(ctx context.Context, c Caller) (User, error) {
	if c.Anonymous() {
		return User{}, ErrUnauthenticated
	}
	var u User
	err := a.read(ctx, c, func(q *db.Queries) (err error) {
		u, err = q.GetUser(ctx, c.User)
		return err
	})
	return u, err
}
