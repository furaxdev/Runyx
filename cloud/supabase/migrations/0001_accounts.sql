-- Runyx cloud accounts: subscriptions and the keepalive row.
-- Users are Supabase Auth users (auth.users); nothing else about them is stored.

create table if not exists public.subscriptions (
  id bigint generated always as identity primary key,
  user_id uuid not null references auth.users (id) on delete cascade,
  plan text not null check (plan in ('pro', 'max')),
  status text not null check (status in ('active', 'trialing', 'past_due', 'canceled', 'expired', 'incomplete')),
  source text not null check (source in ('stripe', 'app_store', 'play_store', 'sandbox')),
  current_period_end timestamptz not null,
  external_id text not null,
  updated_at timestamptz not null default now(),
  unique (source, external_id)
);

create index if not exists subscriptions_user_id on public.subscriptions (user_id);

-- Row level security: a signed-in user may read their own rows; writes
-- only go through the secret-gated functions of 0002.
alter table public.subscriptions enable row level security;
drop policy if exists "read own subscriptions" on public.subscriptions;
create policy "read own subscriptions" on public.subscriptions
  for select to authenticated using (user_id = (select auth.uid()));

-- One row the daily cron rewrites, so a free project never counts as idle.
create table if not exists public.keepalive (
  id int primary key check (id = 1),
  pinged_at timestamptz not null default now()
);
alter table public.keepalive enable row level security;
-- No policy: only runyx_keepalive() (0002) writes it.
