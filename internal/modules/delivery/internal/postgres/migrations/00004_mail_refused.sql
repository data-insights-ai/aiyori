-- When the mail server last refused a digest's, a missed mail's or a
-- confirmation's address, and that address as SHA-256: it is not tried
-- again that day, and the person sees why no mail comes. NULL while mail
-- goes through; the release before this one neither reads nor writes it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE delivery.choices
    ADD COLUMN mail_refused_at timestamptz,
    ADD COLUMN mail_refused_address bytea;
GRANT UPDATE (mail_refused_at, mail_refused_address) ON delivery.choices TO aiyori_app;
