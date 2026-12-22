// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Who is around: the presence, status and do not disturb of the people a
// page shows, typing, and the person's own status.
export { useShownPeople, usePerson } from './peopleQueries';
export type { Person, PresenceState } from './peopleQueries';
export { PresenceWords, StatusMark, WithPresence } from './PersonMarks';
export { MyStatusDialog, useMyStatusLabel } from './StatusMenu';
export { typingEvent, useTypingSender } from './typing';
export { TypingLine } from './TypingLine';
export { useActivity } from './useActivity';
export { useAttended } from './useAttended';
