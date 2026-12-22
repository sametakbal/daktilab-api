# daktilab-api

Backend for [daktilab](https://github.com/sametakbal/daktilab): accounts, cross-device progress sync, the server-scored one-minute test, the leaderboard and the test dictionary. Go + PostgreSQL.

## Running locally

Requires Go 1.24+ and Docker (for PostgreSQL).

```bash
cp .env.example .env           # optional in development
docker compose up -d           # starts Postgres on port 5433
go run ./cmd/daktilab-api      # http://localhost:8080 (auto-applies embedded SQL migrations)
go test ./...                  # unit tests + Postgres flow tests (if Postgres is running)
```

In the frontend, set `VITE_API_URL=http://localhost:8080` in `.env.local` (or run `..\dev.ps1` from the parent workspace).

## Test dictionary

Streams directly into PostgreSQL via `COPY` (constant ~32 MB RAM even for 6.6M Turkish words):

```bash
go build -o daktilab-api ./cmd/daktilab-api
./daktilab-api import-words en ../ALL_ENGLISH_WORDS.txt
./daktilab-api import-words tr ../ALL_TURKISH_WORDS.txt
```

## Deploying

```bash
docker build -t daktilab-api .
```

Produces a ~15 MB static distroless image. Behind a reverse proxy, pass `X-Forwarded-Proto` and `X-Forwarded-Host` so OAuth redirect URIs use the public URL.
