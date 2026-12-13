-- What an import gave a message it made, by person: an acknowledgement
-- ('ack') or a reaction (its emoji). A run again gives only what no run
-- gave before, so one a person withdrew here stays withdrawn. Forgotten
-- with the message (deleted, expired) and with the person (erasure).

-- +goose Up
CREATE TABLE imports.given (
    message_id uuid NOT NULL,
    user_id    uuid NOT NULL,
    what       text NOT NULL,
    run_id     uuid NOT NULL,
    PRIMARY KEY (message_id, user_id, what)
);
CREATE INDEX given_user ON imports.given (user_id);
GRANT SELECT, INSERT, DELETE ON imports.given TO aiyori_app;
