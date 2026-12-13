-- The protocolVersion of the shares protocol the other side named when it
-- connected, raised by its answers to events
-- (docs/adr/0033-api-compatibility-and-versions.md); NULL when it named
-- none or has not connected, which means 1. This side sends it no event
-- type or meaning newer than that.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE shares.shares ADD COLUMN peer_protocol_version integer,
    ADD CONSTRAINT shares_peer_protocol_version_check CHECK (peer_protocol_version >= 1) NOT VALID;
GRANT UPDATE (peer_protocol_version) ON shares.shares TO aiyori_app;
