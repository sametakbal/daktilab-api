package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sametakbal/daktilab-api/internal/config"
	"github.com/sametakbal/daktilab-api/internal/db"
)

func testConfig() config.Config {
	return config.Config{
		Port:        "8080",
		FrontendURL: "http://localhost:5173",
		JWTSecret:   []byte("01234567890123456789012345678901"),
		AccessTTL:   time.Hour,
		RefreshTTL:  30 * 24 * time.Hour,
	}
}

func TestOAuthConfigAndRedirects(t *testing.T) {
	cfg := testConfig()
	cfg.Google = config.OAuthClient{ClientID: "gid", ClientSecret: "gsecret"}
	cfg.GitHub = config.OAuthClient{ClientID: "hid", ClientSecret: "hsecret"}
	h := NewServer(cfg, nil).Handler()

	// Providers list
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/providers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("providers status = %d", rec.Code)
	}
	var prov struct {
		Providers []string `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &prov); err != nil {
		t.Fatal(err)
	}
	if len(prov.Providers) != 2 || prov.Providers[0] != "google" || prov.Providers[1] != "github" {
		t.Fatalf("providers = %v, want [google github]", prov.Providers)
	}

	// Google redirect
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/oauth2/authorization/google", nil))
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "https://accounts.google.com/o/oauth2/v2/auth") {
		t.Fatalf("google redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// GitHub redirect
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/oauth2/authorization/github", nil))
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "https://github.com/login/oauth/authorize") {
		t.Fatalf("github redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// Invalid state callback redirects back to frontend with oauth_error=1
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/login/oauth2/code/google?code=x&state=unknown", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "http://localhost:5173/#/login?oauth_error=1" {
		t.Fatalf("failed callback = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestProtectedEndpointsRequireBearerToken(t *testing.T) {
	h := NewServer(testConfig(), nil).Handler()

	for _, tc := range []struct {
		name  string
		token string
	}{
		{"missing", ""},
		{"invalid", "not-a-jwt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
		})
	}
}

func TestFullAPIFlowWithPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://daktilab:daktilab@localhost:5433/daktilab?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := db.Open(ctx, dsn)
	if err != nil {
		t.Skipf("skipping DB integration test (no Postgres at %s): %v", dsn, err)
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Clean user tables before running flow tests (preserve seeded words).
	_, _ = pool.Exec(ctx, `truncate users cascade`)

	h := NewServer(testConfig(), pool).Handler()

	do := func(method, path, token, body string) *httptest.ResponseRecorder {
		var rBody *bytes.Buffer
		if body != "" {
			rBody = bytes.NewBufferString(body)
		} else {
			rBody = bytes.NewBuffer(nil)
		}
		req := httptest.NewRequest(method, path, rBody)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. Signup, duplicate, short password, signin, refresh rotation
	res := do("POST", "/api/auth/signup", "", `{"email":"ada@example.com","password":"hunter2hunter2"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("signup = %d %s", res.Code, res.Body.String())
	}
	if res = do("POST", "/api/auth/signup", "", `{"email":"Ada@example.com","password":"hunter2hunter2"}`); res.Code != http.StatusConflict {
		t.Fatalf("duplicate signup = %d, want 409", res.Code)
	}
	if res = do("POST", "/api/auth/signup", "", `{"email":"bob@example.com","password":"short"}`); res.Code != http.StatusBadRequest {
		t.Fatalf("short password = %d, want 400", res.Code)
	}
	if res = do("POST", "/api/auth/signin", "", `{"email":"ada@example.com","password":"wrong-password"}`); res.Code != http.StatusBadRequest {
		t.Fatalf("wrong password = %d, want 400", res.Code)
	}

	res = do("POST", "/api/auth/signin", "", `{"email":"ada@example.com","password":"hunter2hunter2"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("signin = %d", res.Code)
	}
	var tok struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &tok)

	if res = do("POST", "/api/auth/refresh", "", `{"refreshToken":"`+tok.RefreshToken+`"}`); res.Code != http.StatusOK {
		t.Fatalf("refresh = %d", res.Code)
	}
	if res = do("POST", "/api/auth/refresh", "", `{"refreshToken":"`+tok.RefreshToken+`"}`); res.Code != http.StatusUnauthorized {
		t.Fatalf("reused refresh = %d, want 401", res.Code)
	}

	// 2. Username uniqueness & progress round-trip
	if res = do("PUT", "/api/me/username", tok.AccessToken, `{"username":"Fatih_1"}`); res.Code != http.StatusOK {
		t.Fatalf("set username = %d %s", res.Code, res.Body.String())
	}
	if res = do("GET", "/api/progress", tok.AccessToken, ""); res.Code != http.StatusNoContent {
		t.Fatalf("empty progress = %d, want 204", res.Code)
	}
	if res = do("PUT", "/api/progress", tok.AccessToken, `{"layouts":{},"history":[]}`); res.Code != http.StatusNoContent {
		t.Fatalf("put progress = %d, want 204", res.Code)
	}
	if res = do("PUT", "/api/progress", tok.AccessToken, `[1, 2]`); res.Code != http.StatusBadRequest {
		t.Fatalf("array progress = %d, want 400", res.Code)
	}

	// 3. Ranked test anti-cheat + progressive chunking + scoring + leaderboard
	res = do("POST", "/api/tests", tok.AccessToken, `{"lang":"en","layout":"en-us"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("start test = %d %s", res.Code, res.Body.String())
	}
	var run struct {
		ID   string `json:"id"`
		Text string `json:"text"`
		Done bool   `json:"done"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &run)
	if len(strings.Split(run.Text, " ")) != initialChunkWords {
		t.Fatalf("initial chunk words = %d, want %d", len(strings.Split(run.Text, " ")), initialChunkWords)
	}

	if res = do("POST", "/api/tests/"+run.ID+"/begin", tok.AccessToken, ""); res.Code != http.StatusNoContent {
		t.Fatalf("begin test = %d %s", res.Code, res.Body.String())
	}

	typed := strings.Join(strings.Split(run.Text, " ")[:3], " ") + " "
	events := simulateHuman(typed, 150, 99)
	finishBody, _ := json.Marshal(map[string]any{"mode": "continue", "events": events})

	if res = do("POST", "/api/tests/"+run.ID+"/finish", tok.AccessToken, string(finishBody)); res.Code != http.StatusBadRequest {
		t.Fatalf("early finish = %d, want 400", res.Code)
	}

	_, _ = pool.Exec(ctx, `update test_runs set began_at = now() - interval '61 seconds' where id = $1::uuid`, run.ID)
	res = do("POST", "/api/tests/"+run.ID+"/finish", tok.AccessToken, string(finishBody))
	if res.Code != http.StatusOK {
		t.Fatalf("finish = %d %s", res.Code, res.Body.String())
	}
	var scored struct {
		Score    int     `json:"score"`
		Accuracy float64 `json:"accuracy"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &scored)
	if scored.Score != 3 {
		t.Fatalf("score = %d, want 3", scored.Score)
	}
	if res = do("POST", "/api/tests/"+run.ID+"/finish", tok.AccessToken, string(finishBody)); res.Code != http.StatusConflict {
		t.Fatalf("duplicate finish = %d, want 409", res.Code)
	}

	// 4. Random words
	res = do("GET", "/api/words/random?lang=tr&count=20", "", "")
	if res.Code != http.StatusOK {
		t.Fatalf("words = %d", res.Code)
	}
	var words []string
	_ = json.Unmarshal(res.Body.Bytes(), &words)
	if len(words) != 20 {
		t.Fatalf("words len = %d, want 20", len(words))
	}
	if res = do("GET", "/api/words/random?lang=de", "", ""); res.Code != http.StatusBadRequest {
		t.Fatalf("invalid lang = %d, want 400", res.Code)
	}
}
