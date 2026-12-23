package app

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Munna-Git/firewebhook/internal/domain"
	"github.com/Munna-Git/firewebhook/internal/security"
)

const (
	minPasswordLen = 10
	maxPasswordLen = 128
	maxEmailLen    = 254
)

// Auth handles accounts and sessions.
type Auth struct {
	users  UserRepo
	tokens TokenIssuer
}

// NewAuth creates the auth service.
func NewAuth(users UserRepo, tokens TokenIssuer) *Auth {
	return &Auth{users: users, tokens: tokens}
}

// Session is a signed-in user plus their token.
type Session struct {
	Token     string
	ExpiresAt time.Time
	User      domain.User
}

// Signup creates an account and signs it in.
func (a *Auth) Signup(ctx context.Context, email, password string) (*Session, error) {
	var problems []domain.FieldError
	email, ok := normalizeEmail(email)
	if !ok {
		problems = append(problems, domain.FieldError{Field: "email", Message: "must be a valid email address"})
	}
	if n := utf8.RuneCountInString(password); n < minPasswordLen || n > maxPasswordLen {
		problems = append(problems, domain.FieldError{Field: "password", Message: "must be between 10 and 128 characters"})
	}
	if len(problems) > 0 {
		return nil, &domain.ValidationError{Fields: problems}
	}

	hash, err := security.HashPassword(password)
	if err != nil {
		return nil, err
	}
	u := &domain.User{ID: domain.NewID(domain.PrefixUser), Email: email, PasswordHash: hash}
	if err := a.users.Create(ctx, u); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return nil, domain.ErrEmailTaken
		}
		return nil, err
	}
	return a.session(u)
}

// Login checks credentials. A wrong password and an unknown email are
// indistinguishable to the caller, in both the error and the response time.
func (a *Auth) Login(ctx context.Context, email, password string) (*Session, error) {
	email, _ = normalizeEmail(email)
	if email == "" || password == "" {
		return nil, domain.NewValidationError("email", "email and password are required")
	}

	u, err := a.users.GetByEmail(ctx, email)
	if errors.Is(err, domain.ErrNotFound) {
		security.BurnPasswordCheck(password)
		return nil, domain.ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}

	ok, err := security.VerifyPassword(u.PasswordHash, password)
	if err != nil || !ok {
		return nil, domain.ErrInvalidCredentials
	}
	return a.session(u)
}

// Me returns the account behind a session.
func (a *Auth) Me(ctx context.Context, userID string) (*domain.User, error) {
	return a.users.GetByID(ctx, userID)
}

func (a *Auth) session(u *domain.User) (*Session, error) {
	token, exp, err := a.tokens.Issue(u.ID)
	if err != nil {
		return nil, err
	}
	return &Session{Token: token, ExpiresAt: exp, User: *u}, nil
}

// normalizeEmail trims and lowercases s and reports whether it is a plain
// address ("a@b.com", not "Name <a@b.com>").
func normalizeEmail(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || len(s) > maxEmailLen {
		return s, false
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s {
		return s, false
	}
	return s, true
}
