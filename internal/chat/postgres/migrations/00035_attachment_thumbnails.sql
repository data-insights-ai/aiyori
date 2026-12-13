-- The size of an image's thumbnail, which the api makes as the image is
-- uploaded (files.Service.Upload); both stay null for every other file and
-- for images from before.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.attachments ADD COLUMN thumb_width integer, ADD COLUMN thumb_height integer;
GRANT UPDATE (thumb_width, thumb_height) ON chat.attachments TO aiyori_app;
