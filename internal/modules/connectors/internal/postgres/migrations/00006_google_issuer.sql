-- Google names itself in its sign-in answers (iss, RFC 9207), and the
-- connections the meetings module handed over were stored without its
-- issuer. A sign-in now stores https://accounts.google.com; an older
-- connection of the same account would look like another issuer's grant,
-- whose tokens are revoked on reconnecting, which at Google ends the new
-- grant too. The issuer is not part of the tokens' sealing. The release
-- before reads the issuer only to compare it on reconnecting, which it
-- cannot do with Google.

-- +goose Up
UPDATE connectors.connections
SET issuer = 'https://accounts.google.com'
WHERE server_id = '0193f2a0-0000-7000-8000-00000000600e' AND issuer = '';
