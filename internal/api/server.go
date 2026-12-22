package api

import (
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sametakbal/daktilab-api/internal/auth"
	"github.com/sametakbal/daktilab-api/internal/config"
	"github.com/sametakbal/daktilab-api/internal/problem"
)

type Server struct {
	cfg    config.Config
	db     *pgxpool.Pool
	tokens *auth.TokenService
	users  *auth.UserService
	authH  *auth.Handlers
	mux    *http.ServeMux
}

func NewServer(cfg config.Config, pool *pgxpool.Pool) *Server {
	tokens := auth.NewTokenService(pool, cfg.JWTSecret, cfg.AccessTTL, cfg.RefreshTTL)
	users := auth.NewUserService(pool)
	s := &Server{
		cfg:    cfg,
		db:     pool,
		tokens: tokens,
		users:  users,
		authH:  auth.NewHandlers(cfg, users, tokens),
		mux:    http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	requireAuth := func(fn http.HandlerFunc) http.HandlerFunc {
		return auth.RequireBearer(s.tokens, fn)
	}

	// Health checks (both /actuator/health for compatibility and /health)
	s.mux.HandleFunc("GET /actuator/health", s.handleHealth)
	s.mux.HandleFunc("GET /health", s.handleHealth)

	// Public auth & OAuth
	s.mux.HandleFunc("GET /api/auth/providers", s.authH.Providers)
	s.mux.HandleFunc("POST /api/auth/signup", s.authH.SignUp)
	s.mux.HandleFunc("POST /api/auth/signin", s.authH.SignIn)
	s.mux.HandleFunc("POST /api/auth/refresh", s.authH.Refresh)
	s.mux.HandleFunc("POST /api/auth/signout", s.authH.SignOut)
	s.mux.HandleFunc("POST /api/auth/exchange", s.authH.Exchange)
	s.mux.HandleFunc("GET /oauth2/authorization/{provider}", s.authH.OAuthStart)
	s.mux.HandleFunc("GET /login/oauth2/code/{provider}", s.authH.OAuthCallback)

	// Public words & leaderboard
	s.mux.HandleFunc("GET /api/words/random", s.handleRandomWords)
	s.mux.HandleFunc("GET /api/leaderboard/wpm", s.handleLeaderboardWPM)
	s.mux.HandleFunc("GET /api/leaderboard/streak", s.handleLeaderboardStreak)

	// Protected endpoints
	s.mux.HandleFunc("GET /api/me", requireAuth(s.handleMe))
	s.mux.HandleFunc("PUT /api/me/username", requireAuth(s.handleSetUsername))
	s.mux.HandleFunc("GET /api/progress", requireAuth(s.handleGetProgress))
	s.mux.HandleFunc("PUT /api/progress", requireAuth(s.handlePutProgress))
	s.mux.HandleFunc("POST /api/tests", requireAuth(s.handleStartTest))
	s.mux.HandleFunc("POST /api/tests/{id}/finish", requireAuth(s.handleFinishTest))
}

func (s *Server) Handler() http.Handler {
	origin := s.cfg.FrontendOrigin()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			reqOrigin := r.Header.Get("Origin")
			if reqOrigin != "" && reqOrigin == origin {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				w.Header().Set("Access-Control-Max-Age", "3600")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Ping(r.Context()); err != nil {
		problem.Write(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	problem.WriteJSON(w, http.StatusOK, map[string]string{"status": "UP"})
}
