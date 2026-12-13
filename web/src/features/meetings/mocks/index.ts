// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Meetings' part of the mock server: the meeting tools, channels' feeds
// and their imports, and people's calls. Chat's reset starts them over
// with its seed.
import { callHandlers } from './calls';
import { meetingHandlers } from './meetings';

export const handlers = [...meetingHandlers, ...callHandlers];
