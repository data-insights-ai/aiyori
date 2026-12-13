-- When the message a notification is about became news, for an
-- assistant's answer only: when it closed (notify.Request.NewsAt). A
-- conversation read before then shows it not, though the answer's id is
-- within the read position, so MarkSeen leaves it unread
-- (notify.Notification.SeenBy). NULL for every other notification.

-- +goose Up
ALTER TABLE notify.notifications ADD COLUMN news_at timestamptz;
