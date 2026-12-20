// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Notifications' part of the mock server, with what waits for the person.
import { notifyHandlers } from './notify';
import { proposalHandlers } from './proposals';

export const handlers = [...notifyHandlers, ...proposalHandlers];
