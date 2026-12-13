-- name: AddPeople :exec
-- People given as a JSON array, in one statement; one stored stays.
INSERT INTO imports.people (run_id, username, email, display_name, teams, deactivated, action, account_id, match_account_id, match_by, kept)
SELECT sqlc.arg(run_id)::uuid, p.username, p.email, p.display_name, p.teams, p.deactivated, p.action, p.account_id, p.match_account_id, p.match_by, p.kept
FROM jsonb_to_recordset(sqlc.arg(people)::jsonb)
    AS p (username text, email text, display_name text, teams text[], deactivated boolean, action text, account_id uuid,
        match_account_id uuid, match_by text, kept boolean)
ON CONFLICT DO NOTHING;

-- name: PeoplePage :many
-- A run's people by username after a cursor, of one team or none (a person
-- deactivated in Mattermost, who goes with any team) when team is set.
SELECT * FROM imports.people
WHERE run_id = $1 AND username > sqlc.arg(after)::text AND (sqlc.arg(team)::text = '' OR sqlc.arg(team)::text = ANY(teams) OR cardinality(teams) = 0)
ORDER BY username LIMIT $2;

-- name: PeopleNamed :many
SELECT * FROM imports.people WHERE run_id = $1 AND username = ANY(sqlc.arg(usernames)::text[]);

-- name: Claimed :many
-- The accounts of ids a person of the run but those of others_than is
-- preselected for, hinted at or kept on, and whether by a kept person.
SELECT account_id AS id, kept FROM imports.people
WHERE run_id = sqlc.arg(run_id)::uuid AND account_id = ANY(sqlc.arg(ids)::uuid[]) AND NOT username = ANY(sqlc.arg(others_than)::text[])
UNION ALL
SELECT match_account_id AS id, false AS kept FROM imports.people
WHERE run_id = sqlc.arg(run_id)::uuid AND match_account_id = ANY(sqlc.arg(ids)::uuid[]) AND NOT username = ANY(sqlc.arg(others_than)::text[]);

-- name: Unclaim :exec
-- Takes the accounts of ids from the run's suggestions: a preselected
-- one leaves its person skipped, a hint goes. Kept people and admins'
-- choices stay.
UPDATE imports.people SET
    action = CASE WHEN account_id = ANY(sqlc.arg(ids)::uuid[]) THEN 'skip' ELSE action END,
    account_id = CASE WHEN account_id = ANY(sqlc.arg(ids)::uuid[]) THEN NULL ELSE account_id END,
    match_by = CASE WHEN match_account_id = ANY(sqlc.arg(ids)::uuid[]) THEN NULL ELSE match_by END,
    match_account_id = CASE WHEN match_account_id = ANY(sqlc.arg(ids)::uuid[]) THEN NULL ELSE match_account_id END
WHERE run_id = sqlc.arg(run_id)::uuid AND suggested AND NOT kept
    AND (account_id = ANY(sqlc.arg(ids)::uuid[]) OR match_account_id = ANY(sqlc.arg(ids)::uuid[]));

-- name: MapPeople :exec
-- Admins' choices given as a JSON array; a kept person stays.
UPDATE imports.people AS p SET action = m.action, account_id = m.account_id, suggested = false
FROM jsonb_to_recordset(sqlc.arg(mappings)::jsonb) AS m (username text, action text, account_id uuid)
WHERE p.run_id = sqlc.arg(run_id)::uuid AND p.username = m.username AND NOT p.kept;

-- name: SuggestedAccounts :many
-- The accounts the run's people are preselected for, no admin chose.
SELECT DISTINCT account_id::uuid FROM imports.people
WHERE run_id = $1 AND suggested AND NOT kept AND action = 'account';

-- name: Withdraw :execrows
-- Skips the people preselected for ids, no admin chose; with the account
-- as an address hint when it is in hinted.
UPDATE imports.people SET
    action = 'skip', account_id = NULL,
    match_account_id = CASE WHEN account_id = ANY(sqlc.arg(hinted)::uuid[]) THEN account_id END,
    match_by = CASE WHEN account_id = ANY(sqlc.arg(hinted)::uuid[]) THEN 'address' END
WHERE run_id = sqlc.arg(run_id)::uuid AND suggested AND NOT kept AND action = 'account'
    AND account_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: KeepPerson :exec
-- A person the run imported keeps where they went.
UPDATE imports.people SET kept = true WHERE run_id = $1 AND username = $2;

-- name: DeletePeople :exec
DELETE FROM imports.people WHERE run_id = $1;

-- name: ForgetPeopleTarget :exec
-- An erased account is no target: its people go, and the run makes them anew.
DELETE FROM imports.people WHERE account_id = $1;

-- name: ForgetPeopleHint :exec
-- Nor is it a hint.
UPDATE imports.people SET match_account_id = NULL, match_by = NULL WHERE match_account_id = $1;
