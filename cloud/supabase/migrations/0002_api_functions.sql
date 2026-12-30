-- Writes from the cloud API (Vercel) go through these two functions
-- instead of the service role key: the API only holds the public anon
-- key and RUNYX_DB_SECRET, whose SHA-256 is stored below. A leak of the
-- API's environment can then at most write subscription rows, not read
-- or change anything else in the project.
--
-- Set the secret once (the hash only, never the secret itself):
--   insert into private.api_secret (id, sha256) values (1, '<hex sha256>')
--   on conflict (id) do update set sha256 = excluded.sha256;

create extension if not exists pgcrypto with schema extensions;
create schema if not exists private;
revoke all on schema private from public, anon, authenticated;

create table if not exists private.api_secret (
  id int primary key check (id = 1),
  sha256 text not null
);

create or replace function private.api_ok(secret text) returns boolean
language sql stable security definer set search_path = ''
as $$
  select exists (
    select 1 from private.api_secret
    where sha256 = encode(extensions.digest(coalesce(secret, ''), 'sha256'), 'hex')
  )
$$;

create or replace function public.runyx_upsert_subscription(
  secret text,
  p_user_id uuid,
  p_plan text,
  p_status text,
  p_source text,
  p_period_end timestamptz,
  p_external_id text
) returns void
language plpgsql security definer set search_path = ''
as $$
begin
  if not private.api_ok(secret) then
    raise exception 'forbidden' using errcode = '42501';
  end if;
  insert into public.subscriptions (user_id, plan, status, source, current_period_end, external_id, updated_at)
  values (p_user_id, p_plan, p_status, p_source, p_period_end, p_external_id, now())
  on conflict (source, external_id) do update set
    user_id = excluded.user_id,
    plan = excluded.plan,
    status = excluded.status,
    current_period_end = excluded.current_period_end,
    updated_at = now();
end
$$;

create or replace function public.runyx_keepalive(secret text) returns void
language plpgsql security definer set search_path = ''
as $$
begin
  if not private.api_ok(secret) then
    raise exception 'forbidden' using errcode = '42501';
  end if;
  insert into public.keepalive (id, pinged_at) values (1, now())
  on conflict (id) do update set pinged_at = now();
end
$$;

revoke all on function public.runyx_upsert_subscription(text, uuid, text, text, text, timestamptz, text) from public;
revoke all on function public.runyx_keepalive(text) from public;
revoke all on function private.api_ok(text) from public, anon, authenticated;
grant execute on function public.runyx_upsert_subscription(text, uuid, text, text, text, timestamptz, text) to anon, authenticated;
grant execute on function public.runyx_keepalive(text) to anon, authenticated;
