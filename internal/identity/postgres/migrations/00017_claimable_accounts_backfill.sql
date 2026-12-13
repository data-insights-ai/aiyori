-- Marks claimable (00016) the accounts an import left, in a transaction
-- of its own, so it takes no table lock beyond the rows it updates and
-- the release still serving goes on reading and writing: a member's
-- account that never had a passkey, a link or a session (sessions are
-- kept until an erasure). An account given a way in while it runs may
-- be marked still; it then has a passkey or a link, which a claim checks
-- under the account's lock (signon claimable), so it is never claimed.

-- +goose Up
UPDATE identity.users u SET claimable = true
WHERE u.kind = 'person' AND u.role = 'member' AND u.deleted_at IS NULL AND NOT u.claimable
  AND NOT EXISTS (SELECT 1 FROM identity.passkeys p WHERE p.user_id = u.id)
  AND NOT EXISTS (SELECT 1 FROM identity.sign_on_links l WHERE l.user_id = u.id)
  AND NOT EXISTS (SELECT 1 FROM identity.sessions s WHERE s.user_id = u.id);
