# daktilab-api (Backend)

Go (`net/http` + `pgx/v5`) + PostgreSQL 17 backend for daktilab (`feat/go` branch).

## Commands

- `docker compose up -d` — Starts PostgreSQL 17 on port `5433`.
- `go run ./cmd/daktilab-api` — Runs API at `http://localhost:8080` and applies embedded SQL migrations (`internal/db/migrations/`).
- `go test ./...` — Runs unit tests (`scoring_test.go`, OAuth/auth tests) and DB integration tests (when Postgres is up on `5433` or `TEST_DATABASE_URL`).
- `go build -o daktilab-api ./cmd/daktilab-api` — Builds single binary (also supports `import-words <tr|en> <file>`).

## Architecture & Invariants

- **Data Access & Migrations**:
  - Uses `pgxpool` with explicit SQL and embedded SQL migrations under `internal/db/migrations/*.sql` (compatible with databases previously initialized by Flyway V1/V2).
- **Security & Auth**:
  - Stateless HS256 bearer JWTs (`internal/auth/tokens.go`); OAuth2 state uses an HMAC-signed `HttpOnly` cookie (`daktilab_oauth_state`).
  - **Never merge** Google/GitHub OAuth logins (`user_identities`) with email/password accounts (`users.email`) by email address — signup does not verify email addresses.
  - Refresh tokens (`refresh_tokens`) and one-time OAuth handoff codes (`auth_codes`) are single-use and stored only as SHA-256 hashes.
  - `JWT_SECRET` must be at least 32 bytes in production (blank generates a random dev key per run).
- **Scoring Parity**: `internal/api/scoring.go` (`CorrectWords`) must compare by Unicode runes (`[]rune`) to match `daktilab/src/engine/metrics.ts` (`correctWords`) for multi-byte Turkish letters.
- **Error Responses**: Return RFC 9457 `ProblemDetail` (`application/problem+json`) via `internal/problem.Write`.
- **Words Table**: `words(lang, n)` uses dense `1..N` indexing per language; `internal/importer/importer.go` streams via `COPY` into a temp table and deduplicates in SQL.
