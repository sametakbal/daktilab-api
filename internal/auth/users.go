package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrUserExists         = errors.New("User already registered")
	ErrInvalidCredentials = errors.New("Invalid login credentials")
)

// Precomputed bcrypt hash (cost 10) used when an email is unknown so timing matches a real check
// without incurring a startup bcrypt cost.
var dummyBcryptHash = []byte("$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy")

type UserService struct {
	db *pgxpool.Pool
}

func NewUserService(db *pgxpool.Pool) *UserService {
	return &UserService{db: db}
}

func (s *UserService) SignUp(ctx context.Context, email, password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	var id string
	err = s.db.QueryRow(ctx,
		`insert into users (email, password_hash) values ($1, $2) returning id::text`,
		normalizeEmail(email), string(hash),
	).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return "", ErrUserExists
		}
		return "", err
	}
	return id, nil
}

func (s *UserService) SignIn(ctx context.Context, email, password string) (string, error) {
	var id string
	var storedHash *string
	err := s.db.QueryRow(ctx,
		`select id::text, password_hash from users where email = $1`,
		normalizeEmail(email),
	).Scan(&id, &storedHash)

	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}

	target := dummyBcryptHash
	if err == nil && storedHash != nil {
		// Support hashes created by Spring's DelegatingPasswordEncoder ("{bcrypt}$2a$...") as well.
		target = []byte(strings.TrimPrefix(*storedHash, "{bcrypt}"))
	}

	pwErr := bcrypt.CompareHashAndPassword(target, []byte(password))
	if err != nil || storedHash == nil || pwErr != nil {
		return "", ErrInvalidCredentials
	}
	return id, nil
}

// FindOrCreateIdentity returns the user behind a Google/GitHub login, creating one on first login.
// Never links to an email/password account by email address because sign-up doesn't verify emails.
func (s *UserService) FindOrCreateIdentity(ctx context.Context, provider, subject string, email *string) (string, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	var userID string
	err = tx.QueryRow(ctx,
		`select user_id::text from user_identities where provider = $1 and subject = $2`,
		provider, subject,
	).Scan(&userID)
	if err == nil {
		return userID, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}

	if err := tx.QueryRow(ctx, `insert into users default values returning id::text`).Scan(&userID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx,
		`insert into user_identities (provider, subject, user_id, email) values ($1, $2, $3, $4)`,
		provider, subject, userID, email,
	); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return userID, nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
