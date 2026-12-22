package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const authCodeTTL = time.Minute

var (
	ErrSessionExpired = errors.New("Session expired, sign in again")
	ErrAuthCodeInvalid = errors.New("Sign-in link expired, try again")
	ErrInvalidToken    = errors.New("Invalid token")
)

type Tokens struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int64  `json:"expiresIn"`
}

type TokenService struct {
	db         *pgxpool.Pool
	secret     []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
}

func NewTokenService(db *pgxpool.Pool, secret []byte, accessTTL, refreshTTL time.Duration) *TokenService {
	return &TokenService{
		db:         db,
		secret:     secret,
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
	}
}

func (s *TokenService) Issue(ctx context.Context, userID string) (Tokens, error) {
	now := time.Now().UTC()
	claims := jwt.RegisteredClaims{
		Issuer:    "daktilab",
		Subject:   userID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(s.accessTTL)),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	access, err := tok.SignedString(s.secret)
	if err != nil {
		return Tokens{}, fmt.Errorf("sign access token: %w", err)
	}

	refresh, err := randomToken()
	if err != nil {
		return Tokens{}, err
	}

	if _, err := s.db.Exec(ctx, `delete from refresh_tokens where user_id = $1 and expires_at < now()`, userID); err != nil {
		return Tokens{}, err
	}
	if _, err := s.db.Exec(ctx,
		`insert into refresh_tokens (token_hash, user_id, expires_at) values ($1, $2, $3)`,
		hashToken(refresh), userID, now.Add(s.refreshTTL),
	); err != nil {
		return Tokens{}, err
	}

	return Tokens{
		AccessToken:  access,
		RefreshToken: refresh,
		ExpiresIn:    int64(s.accessTTL.Seconds()),
	}, nil
}

func (s *TokenService) VerifyAccessToken(tokenStr string) (string, error) {
	var claims jwt.RegisteredClaims
	parsed, err := jwt.ParseWithClaims(tokenStr, &claims, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, ErrInvalidToken
		}
		return s.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil || !parsed.Valid || claims.Subject == "" {
		return "", ErrInvalidToken
	}
	return claims.Subject, nil
}

// Refresh rotates a single-use refresh token and returns a fresh token pair.
func (s *TokenService) Refresh(ctx context.Context, refreshToken string) (Tokens, error) {
	userID, ok, err := s.consume(ctx, "refresh_tokens", "token_hash", refreshToken)
	if err != nil {
		return Tokens{}, err
	}
	if !ok {
		return Tokens{}, ErrSessionExpired
	}
	return s.Issue(ctx, userID)
}

func (s *TokenService) Revoke(ctx context.Context, refreshToken string) error {
	_, err := s.db.Exec(ctx, `delete from refresh_tokens where token_hash = $1`, hashToken(refreshToken))
	return err
}

func (s *TokenService) IssueAuthCode(ctx context.Context, userID string) (string, error) {
	code, err := randomToken()
	if err != nil {
		return "", err
	}
	_, _ = s.db.Exec(ctx, `delete from auth_codes where expires_at < now()`)
	if _, err := s.db.Exec(ctx,
		`insert into auth_codes (code_hash, user_id, expires_at) values ($1, $2, $3)`,
		hashToken(code), userID, time.Now().UTC().Add(authCodeTTL),
	); err != nil {
		return "", err
	}
	return code, nil
}

func (s *TokenService) ExchangeAuthCode(ctx context.Context, code string) (Tokens, error) {
	userID, ok, err := s.consume(ctx, "auth_codes", "code_hash", code)
	if err != nil {
		return Tokens{}, err
	}
	if !ok {
		return Tokens{}, ErrAuthCodeInvalid
	}
	return s.Issue(ctx, userID)
}

func (s *TokenService) consume(ctx context.Context, table, col, token string) (string, bool, error) {
	var userID string
	query := fmt.Sprintf("delete from %s where %s = $1 and expires_at > now() returning user_id::text", table, col)
	err := s.db.QueryRow(ctx, query, hashToken(token)).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return userID, true, nil
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
