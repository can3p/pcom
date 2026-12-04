-- +migrate Up

-- A user's profile picture: the square image the crop step stored. The file is
-- always <id>.jpg, so pages build its URL from the id without a join.
alter table users add column avatar_upload_id uuid references media_uploads(id) on delete set null;

-- +migrate Down
alter table users drop column avatar_upload_id;
