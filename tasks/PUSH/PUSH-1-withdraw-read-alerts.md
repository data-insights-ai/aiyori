---
id: PUSH-1
title: A conversation read on one device withdraws its alerts on the others
status: open
depends: []
---

Reading a conversation closes the alerts of that browser only (the
worker's `closeAlerts`, tag = the conversation's id, delivery's
`pushTag`). A push still shown on the phone stays until it is opened.
Withdrawing it takes a push of its own, and browsers treat a push that
shows nothing differently: Chrome and Firefox allow it within a budget
(Chrome then shows its own "updated in the background" notice), while
Safari requires every push to show a notification and withdraws the
permission of a site that does not. 0.5.x.

Done when:

- When a person's read position in a conversation moves (reading it,
  marking it read, marking everything read), delivery sends their other
  browsers one withdrawal push per conversation and read, with the tag
  and no text, only to subscriptions whose push service tolerates a push
  that shows nothing (Chrome and Firefox endpoints, never Apple's), and
  only where an alert of that conversation was pushed since the last
  withdrawal, so no push goes out for nothing.
- The worker closes the alerts with that tag and shows nothing; what
  the browsers do with a push that shows nothing is checked on a real
  Chrome, Firefox and Safari (macOS and iOS) and written into ADR 0012.
- Withdrawals count toward the push rate limits and are dropped, never
  queued, when a subscription is gone.
- Unit tests for who gets a withdrawal and when not; the handbook's
  notifications page says which browsers withdraw.
