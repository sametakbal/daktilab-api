package auth

import (
	"context"
	"net/http"
	"strings"

	"github.com/sametakbal/daktilab-api/internal/problem"
)

type ctxKey struct{}

// UserID extracts the authenticated user UUID from the request context.
func UserID(ctx context.Context) string {
	id, _ := ctx.Value(ctxKey{}).(string)
	return id
}

// RequireBearer validates an Authorization: Bearer <jwt> header and passes the subject UUID in context.
func RequireBearer(tokens *TokenService, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			problem.Write(w, http.StatusUnauthorized, "Missing bearer token")
			return
		}
		uid, err := tokens.VerifyAccessToken(strings.TrimSpace(strings.TrimPrefix(header, "Bearer ")))
		if err != nil {
			problem.Write(w, http.StatusUnauthorized, "Invalid or expired token")
			return
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, uid)
		next(w, r.WithContext(ctx))
	}
}
