---
id: PUSH-1
title: Alerts read on one device close on the others, checked on real browsers
status: open
depends: []
---

Built: `docs/explanation/notifications.md` (an alert read on one device
closes on the others) and the delivery module's README. The budgets come
from the browsers' source; what a real browser does was not seen yet.

Done when, with Markus on a server with push:

- Chrome and Firefox, on a computer and on Android: an alert closes within
  about 15 seconds after its conversation was read on another device, and
  nothing else shows.
- Safari on macOS and the Home Screen app on an iPhone: the alert stays,
  the next one closes it, and push still arrives the day after.
- What differs is corrected in the code and in the handbook.
