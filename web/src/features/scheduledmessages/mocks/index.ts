// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Scheduled messages' part of the mock server, with the summary of the
// later lists and their state, which drafts and reminders share.
import { resetScheduleMock } from './laterState';
import { proposalHandlers } from './proposals';
import { scheduledHandlers } from './scheduled';

// The lists start with their demo when the feature's mocks load, after
// chat's, whose channels they belong to; laterState seeds nothing on its
// own import, which the browser's scheduler makes first.
resetScheduleMock();

export const handlers = [...scheduledHandlers, ...proposalHandlers];
export { addProposal } from './proposals';

/** Resets the state after each test. */
export function reset() {
  resetScheduleMock();
}
