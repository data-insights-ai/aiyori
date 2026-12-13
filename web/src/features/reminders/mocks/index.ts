// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Reminders' part of the mock server; their state is the later lists'
// (scheduledmessages/mocks/laterState.ts), which that feature resets.
import { reminderHandlers } from './reminders';

export const handlers = reminderHandlers;
