-- A person's avatar is the picture they uploaded (or an import brought),
-- else the picture of their Google account, taken at sign-on and stored
-- apart, so removing the upload shows it at once. avatar_picture is the
-- SHA-256 of the stored sign-on picture's address, so a sign-on fetches
-- it again only when Google's changed; avatar_picture_version its
-- version. avatar_version stays the version of the picture shown, whose
-- files stay where they were: the sign-on picture is shown exactly when
-- both versions are equal. The release before writes only avatar_version
-- and reads only those files, so its uploads and removals read right:
-- an upload is another version, a removal shows none. The table lock
-- that adding the columns takes waits at most a few seconds behind a
-- running query; on a timeout the migration changes nothing and fails,
-- and running it again retries it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.profiles
    ADD COLUMN avatar_picture bytea CHECK (length(avatar_picture) = 32),
    ADD COLUMN avatar_picture_version uuid,
    ADD CONSTRAINT profiles_avatar_picture CHECK ((avatar_picture IS NULL) = (avatar_picture_version IS NULL));
