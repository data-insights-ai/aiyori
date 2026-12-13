// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Google's part of the mock server: a person's calendars, Drive,
// documents and own mail at the Google accounts they connected (the
// connectors mock).
import { calendarHandlers } from './calendar';
import { documentHandlers } from './documents';
import { driveHandlers } from './drive';
import { myMailHandlers } from './myMail';

export const handlers = [
  ...calendarHandlers,
  ...driveHandlers,
  ...documentHandlers,
  ...myMailHandlers,
];
