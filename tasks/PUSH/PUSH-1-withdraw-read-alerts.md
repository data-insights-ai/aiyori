---
id: PUSH-1
title: A conversation read on one device withdraws its alerts on the others
status: open
depends: []
---

Reading a conversation closes the alerts of that browser only (the
worker's `closeAlerts`, tag = the conversation's id, delivery's
`pushTag`; the main view closes alerts of no thread, a thread its own,
by the push's `thread`). A push still shown on the phone stays until it
is opened.
Withdrawing it takes a push of its own, and browsers treat a push that
shows nothing differently: Chrome and Firefox allow it within a budget
(Chrome then shows its own "updated in the background" notice), while
Safari requires every push to show a notification and withdraws the
permission of a site that does not. 0.5.x.

Done when:

- When a person's read position moves in a conversation's main view or
  in a thread (reading it, marking it read, marking everything read),
  delivery sends their other browsers one withdrawal push per place and
  read, with the tag, the thread (none for the main view) and no text,
  closing there what `closeAlerts` closes here; only to subscriptions
  whose push service tolerates a push that shows nothing (Chrome and
  Firefox endpoints, never Apple's), and only where an alert of that
  place was pushed since the last withdrawal, so no push goes out for
  nothing.
- A withdrawal never costs more than the alert it removes: each
  subscription gets at most a fixed number of withdrawals per window,
  set below the budget the browsers allow for pushes that show nothing,
  and none once that is used up; the alert then stays, as today.
- The worker closes the alerts with that tag and thread and shows
  nothing; what the browsers do with a push that shows nothing, and
  their budgets, are checked on a real Chrome, Firefox and Safari (macOS
  and iOS) and written into docs/explanation/notifications.md.
- Withdrawals count toward the push rate limits and are dropped, never
  queued, when a subscription is gone.
- Unit tests for who gets a withdrawal and when not; the handbook's
  notifications page says which browsers withdraw.
