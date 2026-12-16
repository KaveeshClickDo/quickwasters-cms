-- Two-step login: the time step of the last code an account used, so a code works
-- once even within the minute and a half it's accepted.

-- +goose Up
alter table users add column totp_last_step bigint not null default 0;

-- +goose Down
alter table users drop column totp_last_step;
