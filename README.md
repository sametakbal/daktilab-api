# daktilab-api

Backend for [daktilab](https://github.com/sametakbal/daktilab): accounts, cross-device progress sync, the server-scored one-minute test, the leaderboard and the test dictionary. Spring Boot 4 + Java 25 + PostgreSQL.

## Running locally

Requires Java 25 and Docker. Maven doesn't need to be installed; use the wrapper.

```bash
cp .env.example .env     # optional in development
./mvnw spring-boot:run   # http://localhost:8080; starts Postgres from compose.yaml (port 5433)
./mvnw test              # starts its own throwaway Postgres with Testcontainers
```

In the frontend, set `VITE_API_URL=http://localhost:8080` in `.env.local`.

Flyway runs the migrations in [src/main/resources/db/migration](src/main/resources/db/migration) on startup and seeds the dictionary with the frontend's bundled word lists.

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `JWT_SECRET` | random per run | At least 32 characters. **Required in production**, otherwise every restart signs everyone out. |
| `FRONTEND_URL` | `http://localhost:5173` | OAuth logins redirect back here; CORS allows its origin. |
| `DB_URL` / `DB_USER` / `DB_PASSWORD` | compose.yaml's database | |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | – | Turns on "Continue with Google". |
| `GITHUB_CLIENT_ID` / `GITHUB_CLIENT_SECRET` | – | Turns on "Continue with GitHub". |
| `PORT` | `8080` | |

### OAuth

Create an OAuth app with each provider and register these redirect URIs:

- Google ([Cloud Console → Credentials](https://console.cloud.google.com/apis/credentials), type "Web application"): `<backend url>/login/oauth2/code/google`
- GitHub ([Settings → Developer settings → OAuth Apps](https://github.com/settings/developers)): `<backend url>/login/oauth2/code/github`

Only providers with both an id and a secret are enabled; the frontend asks `/api/auth/providers` which buttons to show.

## Test dictionary

The one-minute test draws from the `words` table. To load the full dictionaries (one word per line; safe to re-run, each run replaces that language):

```bash
./mvnw -q package -DskipTests
java -Xmx4g -jar target/daktilab-api-0.0.1-SNAPSHOT.jar import-words en ../ALL_ENGLISH_WORDS.txt
java -Xmx4g -jar target/daktilab-api-0.0.1-SNAPSHOT.jar import-words tr ../ALL_TURKISH_WORDS.txt
```

It lowercases each line, keeps 2–20 letter words made of that language's letters and drops duplicates. The Turkish file (~6.6 million words) needs about 4 GB of heap while importing.

## API

Errors are [problem details](https://www.rfc-editor.org/rfc/rfc9457) (`{ "status", "title", "detail" }`). Endpoints marked 🔒 need `Authorization: Bearer <accessToken>`.

| | Endpoint | |
| --- | --- | --- |
| | `POST /api/auth/signup`, `POST /api/auth/signin` | `{ email, password }` → `{ accessToken, refreshToken, expiresIn }` |
| | `POST /api/auth/refresh` | `{ refreshToken }` → new token pair; the old refresh token stops working |
| | `POST /api/auth/signout` | `{ refreshToken }` |
| | `GET /api/auth/providers` | `{ providers: ["google", "github"] }` |
| | `GET /oauth2/authorization/{provider}` | Browser login; returns to `FRONTEND_URL/#/login?oauth_code=…` |
| | `POST /api/auth/exchange` | `{ code }` → token pair |
| 🔒 | `GET /api/me` | `{ id, email, profile: { id, username } \| null }` |
| 🔒 | `PUT /api/me/username` | `{ username }` → profile; 409 when taken |
| 🔒 | `GET` / `PUT /api/progress` | The progress snapshot as JSON (204 when none) |
| 🔒 | `POST /api/tests` | `{ lang, layout }` → `{ id, text }`; needs a username |
| 🔒 | `POST /api/tests/{id}/finish` | `{ typed, accuracy }` → `{ score }` |
| | `GET /api/words/random?lang=tr&count=800` | Random words (max 1000) |
| | `GET /api/leaderboard/wpm?layout=tr-q`, `GET /api/leaderboard/streak` | `[{ username, value }]` |

### How ranked tests stay honest

`POST /api/tests` picks the passage and records the start time on the server. `finish` rejects results submitted less than 59 seconds after the start, or more than 2 hours after it, or a second time. It then scores the typed text against the stored passage itself, using the same rule as the frontend: a word counts once its last letter is typed and every character in it matches.

### Accounts

Access tokens are HS256 JWTs that last 1 hour. Refresh tokens last 30 days, can be used once, and are stored only as SHA-256 hashes. Passwords are hashed with bcrypt. A Google/GitHub login is never merged with an email account that has the same address, because sign-up doesn't verify email addresses.

## Deploying

`./mvnw spring-boot:build-image` builds an OCI image, or run the jar with `java -jar`. Behind a reverse proxy, pass `X-Forwarded-*` headers so OAuth redirect URIs use the public URL.
