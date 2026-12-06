-- +migrate Up

-- A post is deleted outright; its id and author are kept here, so a tab still
-- editing it is told the post was deleted, and offered to keep its text as a
-- new draft, rather than getting the not found a stranger gets.
create table deleted_posts (
  id uuid primary key,
  user_id uuid not null references users(id) on delete cascade,
  deleted_at timestamptz not null default now()
);

-- +migrate Down
drop table deleted_posts;
