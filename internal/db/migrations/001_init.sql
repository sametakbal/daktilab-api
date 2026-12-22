-- daktilab schema: accounts, profiles, cloud progress sync, server-scored tests, leaderboard, test dictionary.

create table users (
  id uuid primary key default gen_random_uuid(),
  -- Set only for email/password accounts; OAuth accounts are identified through user_identities.
  email text unique,
  password_hash text,
  created_at timestamptz not null default now()
);

-- Google/GitHub logins. Never linked to an email/password account by email address,
-- because sign-up doesn't verify emails (that would let anyone pre-claim someone else's account).
create table user_identities (
  provider text not null,
  subject text not null,
  user_id uuid not null references users (id) on delete cascade,
  email text,
  created_at timestamptz not null default now(),
  primary key (provider, subject)
);

-- Opaque refresh tokens and one-time OAuth hand-off codes, stored as SHA-256 hashes.
create table refresh_tokens (
  token_hash text primary key,
  user_id uuid not null references users (id) on delete cascade,
  expires_at timestamptz not null
);
create index refresh_tokens_user_idx on refresh_tokens (user_id);

create table auth_codes (
  code_hash text primary key,
  user_id uuid not null references users (id) on delete cascade,
  expires_at timestamptz not null
);

create table profiles (
  id uuid primary key references users (id) on delete cascade,
  username text not null,
  created_at timestamptz not null default now()
);
create unique index profiles_username_idx on profiles (lower(username));

create table progress_sync (
  user_id uuid primary key references users (id) on delete cascade,
  data jsonb not null check (jsonb_typeof(data) = 'object'),
  updated_at timestamptz not null default now()
);

create table daily_test_scores (
  id bigserial primary key,
  user_id uuid not null references profiles (id) on delete cascade,
  layout text not null check (layout in ('tr-q', 'tr-f', 'en-us')),
  test_date date not null,
  wpm numeric not null check (wpm between 0 and 400),
  accuracy numeric not null check (accuracy between 0 and 100),
  created_at timestamptz not null default now()
);
create index daily_test_scores_user_date_idx on daily_test_scores (user_id, test_date);

create table personal_bests (
  user_id uuid not null references profiles (id) on delete cascade,
  layout text not null check (layout in ('tr-q', 'tr-f', 'en-us')),
  best_wpm numeric not null check (best_wpm between 0 and 400),
  best_accuracy numeric not null check (best_accuracy between 0 and 100),
  achieved_at timestamptz not null default now(),
  primary key (user_id, layout)
);
create index personal_bests_layout_idx on personal_bests (layout, best_wpm desc);

create table user_stats (
  user_id uuid primary key references profiles (id) on delete cascade,
  current_streak int not null default 0,
  longest_streak int not null default 0,
  last_practice_date date,
  updated_at timestamptz not null default now()
);

-- A ranked test: the server picks the passage and stamps the start time, so scores can't be forged.
create table test_runs (
  id uuid primary key default gen_random_uuid(),
  user_id uuid not null references profiles (id) on delete cascade,
  lang text not null check (lang in ('tr', 'en')),
  layout text not null check (layout in ('tr-q', 'tr-f', 'en-us')),
  passage text not null,
  started_at timestamptz not null default now(),
  finished_at timestamptz,
  score int
);
create index test_runs_user_idx on test_runs (user_id, started_at);

create table words (
  lang text not null check (lang in ('tr', 'en')),
  -- Dense 1..N per language, so random picks are primary-key lookups instead of a full scan.
  n integer not null,
  word text not null,
  primary key (lang, n)
);
