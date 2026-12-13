-- How long a notification may stay unread before web push sends it to all
-- of the person's browsers, even while they use Aiyori on another device
-- (Slack's and WhatsApp's delay to the phone): at once, after two or after
-- five minutes; two until they choose.

-- +goose Up
ALTER TABLE delivery.choices
    ADD COLUMN push_delay_seconds smallint NOT NULL DEFAULT 120 CHECK (push_delay_seconds IN (0, 120, 300));
GRANT UPDATE (push_delay_seconds) ON delivery.choices TO aiyori_app;
