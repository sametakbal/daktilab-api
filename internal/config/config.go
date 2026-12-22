package config

import (
	"bufio"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"
)

type OAuthClient struct {
	ClientID     string
	ClientSecret string
}

func (c OAuthClient) Configured() bool {
	return strings.TrimSpace(c.ClientID) != "" && strings.TrimSpace(c.ClientSecret) != ""
}

type Config struct {
	Port        string
	DatabaseURL string
	FrontendURL string
	JWTSecret   []byte
	AccessTTL   time.Duration
	RefreshTTL  time.Duration
	Google      OAuthClient
	GitHub      OAuthClient
}

// Load reads optional .env in the working directory (real env vars take precedence)
// and builds a validated Config.
func Load() (Config, error) {
	fileEnv := readDotEnv(".env")
	get := func(key, fallback string) string {
		if v, ok := os.LookupEnv(key); ok {
			return v
		}
		if v, ok := fileEnv[key]; ok {
			return v
		}
		return fallback
	}

	rawSecret := strings.TrimSpace(get("JWT_SECRET", ""))
	var jwtSecret []byte
	if rawSecret == "" {
		slog.Warn("JWT_SECRET is not set; using a random key, so everyone is signed out when the server restarts")
		jwtSecret = make([]byte, 32)
		if _, err := rand.Read(jwtSecret); err != nil {
			return Config{}, fmt.Errorf("generate jwt secret: %w", err)
		}
	} else {
		jwtSecret = []byte(rawSecret)
		if len(jwtSecret) < 32 {
			return Config{}, fmt.Errorf("JWT_SECRET must be at least 32 characters")
		}
	}

	dbURL := resolveDatabaseURL(
		get("DATABASE_URL", ""),
		get("DB_URL", ""),
		get("DB_USER", "daktilab"),
		get("DB_PASSWORD", "daktilab"),
	)

	return Config{
		Port:        get("PORT", "8080"),
		DatabaseURL: dbURL,
		FrontendURL: get("FRONTEND_URL", "http://localhost:5173"),
		JWTSecret:   jwtSecret,
		AccessTTL:   time.Hour,
		RefreshTTL:  30 * 24 * time.Hour,
		Google: OAuthClient{
			ClientID:     strings.TrimSpace(get("GOOGLE_CLIENT_ID", "")),
			ClientSecret: strings.TrimSpace(get("GOOGLE_CLIENT_SECRET", "")),
		},
		GitHub: OAuthClient{
			ClientID:     strings.TrimSpace(get("GITHUB_CLIENT_ID", "")),
			ClientSecret: strings.TrimSpace(get("GITHUB_CLIENT_SECRET", "")),
		},
	}, nil
}

// ConfiguredProviders returns configured OAuth provider IDs in stable order.
func (c Config) ConfiguredProviders() []string {
	out := make([]string, 0, 2)
	if c.Google.Configured() {
		out = append(out, "google")
	}
	if c.GitHub.Configured() {
		out = append(out, "github")
	}
	return out
}

// FrontendOrigin returns scheme://host[:port] for CORS.
func (c Config) FrontendOrigin() string {
	u, err := url.Parse(c.FrontendURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return c.FrontendURL
	}
	return u.Scheme + "://" + u.Host
}

// FrontendRoute builds a HashRouter URL under FrontendURL.
func (c Config) FrontendRoute(route string) string {
	return strings.TrimRight(c.FrontendURL, "/") + "/#" + route
}

func resolveDatabaseURL(databaseURL, dbURL, user, password string) string {
	raw := strings.TrimSpace(databaseURL)
	if raw == "" {
		raw = strings.TrimSpace(dbURL)
	}
	if raw == "" {
		raw = "postgres://localhost:5433/daktilab?sslmode=disable"
	}
	raw = strings.TrimPrefix(raw, "jdbc:")
	if strings.HasPrefix(raw, "postgresql://") {
		raw = "postgres://" + strings.TrimPrefix(raw, "postgresql://")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if u.User == nil && user != "" {
		u.User = url.UserPassword(user, password)
	}
	return u.String()
}

func readDotEnv(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		if k != "" {
			out[k] = v
		}
	}
	return out
}
