-- A remote server's tokens are now sealed bound to where the work role
-- sends them: issuer, token and revocation endpoints, client and resource
-- (docs/explanation/assistants.md#who-pays). The api, which writes connections but opens no token, could
-- otherwise point a connection, or a revocation job, at its own endpoint
-- and have the work role deliver the token there. The tokens sealed
-- before lack that binding; this lists them, and the work role binds each
-- (Runtime.BindSeals) and removes it from the list. The list keeps each
-- connection's endpoints as they were here, while the api was stopped;
-- a connection whose row no longer matches them is dropped unbound.
-- Only the migration adds to the list, so the api cannot have a token
-- opened without the binding. The release before neither reads nor
-- writes the table.
--
-- A connection made with a token named no resource; it is the server's
-- address, to which alone the work role sends the token.

-- +goose Up
UPDATE connectors.connections c SET resource = s.url
FROM connectors.servers s WHERE s.id = c.server_id AND s.kind <> 'builtin' AND c.resource = '';

CREATE TABLE connectors.unbound_seals (
    connection_id       uuid PRIMARY KEY,
    issuer              text NOT NULL,
    token_endpoint      text NOT NULL,
    revocation_endpoint text NOT NULL,
    client_id           text NOT NULL,
    resource            text NOT NULL
);
INSERT INTO connectors.unbound_seals (connection_id, issuer, token_endpoint, revocation_endpoint, client_id, resource)
SELECT c.id, c.issuer, c.token_endpoint, c.revocation_endpoint, c.client_id, c.resource FROM connectors.connections c
JOIN connectors.servers s ON s.id = c.server_id WHERE s.kind <> 'builtin';

GRANT SELECT, DELETE ON connectors.unbound_seals TO aiyori_work;
