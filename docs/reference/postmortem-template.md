# Postmortem template

Copy this page for an incident: an outage, data lost or exposed, a
vulnerability exploited or reported, a release rolled back, or a failed
restore test (deploy/OPERATIONS.md, "Backup and restore"). Write it once
the service is stable, without blame. Keep it with the operator's notes;
send it to a customer or reporter who must see it.

## Summary

What happened, to whom and for how long, in three sentences at most.

## Impact

- People and workspaces affected:
- What they could not do, or what data was lost or exposed:
- Duration, from the first effect to the last:
- Releases involved:

## Timeline

Times in UTC, from the first sign to the all-clear.

| Time | Event |
|---|---|
| | |

## Detection

How and when the incident became known. If an alert should have fired
and did not, why.

## Cause

The chain from the trigger to the impact, down to the cause a change
removes. Name the commit, configuration or step.

## Resolution

What stopped the impact: a hotfix (its version), a rollback, a restore,
a configuration change.

## What went well

## What went badly

## Actions

Each action removes a cause or shortens detection or recovery. A gap in
rho-kit gets a ticket there.

| Action | Owner | Done when |
|---|---|---|
| | | |
