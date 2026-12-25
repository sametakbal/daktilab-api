-- Anti-cheat metadata for ranked test runs: progressive chunk delivery, first-key clock, and one-strike invalidation.

alter table test_runs
  add column if not exists began_at timestamptz,
  add column if not exists revealed_words int not null default 0,
  add column if not exists chunk_log jsonb not null default '[]'::jsonb,
  add column if not exists invalidated boolean not null default false;
