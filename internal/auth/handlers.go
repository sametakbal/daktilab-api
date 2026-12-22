package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sametakbal/daktilab-api/internal/config"
	"github.com/sametakbal/daktilab-api/internal/problem"
)

const oauthStateCookie = "daktilab_oauth_state"

type Handlers struct {
	cfg    config.Config
	users  *UserService
	tokens *TokenService
	http   *http.Client
}

func NewHandlers(cfg config.Config, users *UserService, tokens *TokenService) *Handlers {
	return &Handlers{
		cfg:    cfg,
		users:  users,
		tokens: tokens,
		http:   &http.Client{Timeout: 10 * time.Second},
	}
}

type credentialsReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type refreshReq struct {
	RefreshToken string `json:"refreshToken"`
}

type codeReq struct {
	Code string `json:"code"`
}

func (h *Handlers) Providers(w http.ResponseWriter, r *http.Request) {
	problem.WriteJSON(w, http.StatusOK, map[string][]string{"providers": h.cfg.ConfiguredProviders()})
}

func (h *Handlers) SignUp(w http.ResponseWriter, r *http.Request) {
	var body credentialsReq
	if err := decodeJSON(r, &body); err != nil {
		problem.Write(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if detail := validateCredentials(body); detail != "" {
		problem.Write(w, http.StatusBadRequest, detail)
		return
	}
	uid, err := h.users.SignUp(r.Context(), body.Email, body.Password)
	if err != nil {
		if errors.Is(err, ErrUserExists) {
			problem.Write(w, http.StatusConflict, err.Error())
			return
		}
		problem.Write(w, http.StatusInternalServerError, "Could not create account")
		return
	}
	tokens, err := h.tokens.Issue(r.Context(), uid)
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not issue tokens")
		return
	}
	problem.WriteJSON(w, http.StatusOK, tokens)
}

func (h *Handlers) SignIn(w http.ResponseWriter, r *http.Request) {
	var body credentialsReq
	if err := decodeJSON(r, &body); err != nil {
		problem.Write(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if detail := validateCredentials(body); detail != "" {
		problem.Write(w, http.StatusBadRequest, detail)
		return
	}
	uid, err := h.users.SignIn(r.Context(), body.Email, body.Password)
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			problem.Write(w, http.StatusBadRequest, err.Error())
			return
		}
		problem.Write(w, http.StatusInternalServerError, "Could not sign in")
		return
	}
	tokens, err := h.tokens.Issue(r.Context(), uid)
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not issue tokens")
		return
	}
	problem.WriteJSON(w, http.StatusOK, tokens)
}

func (h *Handlers) Refresh(w http.ResponseWriter, r *http.Request) {
	var body refreshReq
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.RefreshToken) == "" {
		problem.Write(w, http.StatusBadRequest, "refreshToken: must not be blank")
		return
	}
	tokens, err := h.tokens.Refresh(r.Context(), body.RefreshToken)
	if err != nil {
		if errors.Is(err, ErrSessionExpired) {
			problem.Write(w, http.StatusUnauthorized, err.Error())
			return
		}
		problem.Write(w, http.StatusInternalServerError, "Could not refresh token")
		return
	}
	problem.WriteJSON(w, http.StatusOK, tokens)
}

func (h *Handlers) SignOut(w http.ResponseWriter, r *http.Request) {
	var body refreshReq
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.RefreshToken) == "" {
		problem.Write(w, http.StatusBadRequest, "refreshToken: must not be blank")
		return
	}
	if err := h.tokens.Revoke(r.Context(), body.RefreshToken); err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not sign out")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) Exchange(w http.ResponseWriter, r *http.Request) {
	var body codeReq
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Code) == "" {
		problem.Write(w, http.StatusBadRequest, "code: must not be blank")
		return
	}
	tokens, err := h.tokens.ExchangeAuthCode(r.Context(), body.Code)
	if err != nil {
		if errors.Is(err, ErrAuthCodeInvalid) {
			problem.Write(w, http.StatusBadRequest, err.Error())
			return
		}
		problem.Write(w, http.StatusInternalServerError, "Could not exchange code")
		return
	}
	problem.WriteJSON(w, http.StatusOK, tokens)
}

// OAuthStart redirects the browser to Google or GitHub with an HMAC-signed state cookie.
func (h *Handlers) OAuthStart(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	client, authURL, scope, ok := h.oauthConfig(provider)
	if !ok {
		problem.Write(w, http.StatusNotFound, "OAuth provider is not configured")
		return
	}

	state, err := randomToken()
	if err != nil {
		problem.Write(w, http.StatusInternalServerError, "Could not start OAuth login")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookie,
		Value:    h.signState(provider, state),
		Path:     "/login/oauth2",
		MaxAge:   300,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
	})

	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", client.ClientID)
	q.Set("redirect_uri", callbackURL(r, provider))
	q.Set("scope", scope)
	q.Set("state", state)
	http.Redirect(w, r, authURL+"?"+q.Encode(), http.StatusFound)
}

// OAuthCallback completes Google/GitHub OAuth and redirects back to the frontend with a one-time code.
func (h *Handlers) OAuthCallback(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	fail := func(reason string) {
		slog.Info("OAuth login failed", "provider", provider, "reason", reason)
		clearStateCookie(w)
		http.Redirect(w, r, h.cfg.FrontendRoute("/login?oauth_error=1"), http.StatusFound)
	}

	client, _, _, ok := h.oauthConfig(provider)
	if !ok {
		fail("provider not configured")
		return
	}

	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie(oauthStateCookie)
	if err != nil || code == "" || state == "" || !h.verifyState(provider, state, cookie.Value) {
		fail("invalid oauth state")
		return
	}
	clearStateCookie(w)

	subject, email, err := h.fetchOAuthIdentity(r.Context(), provider, client, code, callbackURL(r, provider))
	if err != nil {
		fail(err.Error())
		return
	}

	uid, err := h.users.FindOrCreateIdentity(r.Context(), provider, subject, email)
	if err != nil {
		fail("identity store failed")
		return
	}
	handoff, err := h.tokens.IssueAuthCode(r.Context(), uid)
	if err != nil {
		fail("auth code failed")
		return
	}

	http.Redirect(w, r, h.cfg.FrontendRoute("/login?oauth_code="+url.QueryEscape(handoff)), http.StatusFound)
}

func (h *Handlers) oauthConfig(provider string) (config.OAuthClient, string, string, bool) {
	switch provider {
	case "google":
		if h.cfg.Google.Configured() {
			return h.cfg.Google, "https://accounts.google.com/o/oauth2/v2/auth", "openid email", true
		}
	case "github":
		if h.cfg.GitHub.Configured() {
			return h.cfg.GitHub, "https://github.com/login/oauth/authorize", "read:user", true
		}
	}
	return config.OAuthClient{}, "", "", false
}

func (h *Handlers) fetchOAuthIdentity(ctx context.Context, provider string, client config.OAuthClient, code, redirectURI string) (string, *string, error) {
	switch provider {
	case "google":
		accessToken, err := h.exchangeOAuthToken(ctx, "https://oauth2.googleapis.com/token", client, code, redirectURI)
		if err != nil {
			return "", nil, err
		}
		var info struct {
			Sub   string `json:"sub"`
			Email string `json:"email"`
		}
		if err := h.getJSON(ctx, "https://openidconnect.googleapis.com/v1/userinfo", accessToken, &info); err != nil {
			return "", nil, err
		}
		if info.Sub == "" {
			return "", nil, errors.New("missing google sub")
		}
		var emailPtr *string
		if info.Email != "" {
			emailPtr = &info.Email
		}
		return info.Sub, emailPtr, nil

	case "github":
		accessToken, err := h.exchangeOAuthToken(ctx, "https://github.com/login/oauth/access_token", client, code, redirectURI)
		if err != nil {
			return "", nil, err
		}
		var info struct {
			ID    int64  `json:"id"`
			Email string `json:"email"`
		}
		if err := h.getJSON(ctx, "https://api.github.com/user", accessToken, &info); err != nil {
			return "", nil, err
		}
		if info.ID == 0 {
			return "", nil, errors.New("missing github id")
		}
		var emailPtr *string
		if info.Email != "" {
			emailPtr = &info.Email
		}
		return strconv.FormatInt(info.ID, 10), emailPtr, nil
	}
	return "", nil, errors.New("unsupported provider")
}

func (h *Handlers) exchangeOAuthToken(ctx context.Context, tokenURL string, client config.OAuthClient, code, redirectURI string) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", client.ClientID)
	form.Set("client_secret", client.ClientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	res, err := h.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return "", fmt.Errorf("token endpoint returned %d", res.StatusCode)
	}
	var payload struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil || payload.AccessToken == "" {
		return "", errors.New("missing access_token")
	}
	return payload.AccessToken, nil
}

func (h *Handlers) getJSON(ctx context.Context, endpoint, bearer string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/json")
	res, err := h.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return fmt.Errorf("userinfo returned %d", res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(dst)
}

func (h *Handlers) signState(provider, state string) string {
	mac := hmac.New(sha256.New, h.cfg.JWTSecret)
	mac.Write([]byte(provider + ":" + state))
	return state + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (h *Handlers) verifyState(provider, state, cookieVal string) bool {
	expected := h.signState(provider, state)
	return hmac.Equal([]byte(expected), []byte(cookieVal))
}

func clearStateCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookie,
		Value:    "",
		Path:     "/login/oauth2",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func callbackURL(r *http.Request, provider string) string {
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	} else if idx := strings.Index(host, ","); idx >= 0 {
		host = strings.TrimSpace(host[:idx])
	}
	return fmt.Sprintf("%s://%s/login/oauth2/code/%s", scheme, host, provider)
}

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if idx := strings.Index(proto, ","); idx >= 0 {
		proto = strings.TrimSpace(proto[:idx])
	}
	return strings.EqualFold(proto, "https")
}

func validateCredentials(c credentialsReq) string {
	var errs []string
	email := strings.TrimSpace(c.Email)
	if email == "" || len(email) > 254 {
		errs = append(errs, "email: must be a valid email address")
	} else if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		errs = append(errs, "email: must be a well-formed email address")
	}
	pwLen := utf8.RuneCountInString(c.Password)
	if strings.TrimSpace(c.Password) == "" || pwLen < 8 || pwLen > 72 {
		errs = append(errs, "password: size must be between 8 and 72")
	}
	return strings.Join(errs, "; ")
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	return dec.Decode(dst)
}
