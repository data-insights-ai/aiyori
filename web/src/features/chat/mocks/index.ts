// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Chat's part of the mock server: conversations and messages with their
// seed, reactions, followed threads, forms, message actions, files, pins and saves, the
// sidebar and each channel's changes.
import { channelFileHandlers } from './channelFiles';
import { changeHandlers } from './changes';
import { chatHandlers, resetChatMock } from './chat';
import { formHandlers } from './forms';
import { anonymousPollHandlers } from './anonymousPolls';
import { sealedPollHandlers } from './sealedPolls';
import { messageActionHandlers } from './messageActions';
import { organizingHandlers } from './organizing';
import { directoryHandlers } from './channelDirectory';
import { reactionHandlers } from './reactions';
import { channelSettingsHandlers } from './channelSettings';
import { labelHandlers, resetLabelsMock } from './labels';
import { threadHandlers } from './threads';
import { hiddenHandlers, resetSidebarMock, sidebarHandlers } from './sidebar';
import { resetMockChanges } from '../../../mocks/realtime';

export const handlers = [
  ...chatHandlers,
  ...directoryHandlers,
  ...reactionHandlers,
  ...channelSettingsHandlers,
  ...labelHandlers,
  ...threadHandlers,
  ...formHandlers,
  ...sealedPollHandlers,
  ...anonymousPollHandlers,
  ...messageActionHandlers,
  ...channelFileHandlers,
  ...organizingHandlers,
  ...sidebarHandlers,
  ...hiddenHandlers,
  ...changeHandlers,
];

/** Resets the state after each test. */
export function reset() {
  resetChatMock();
  resetSidebarMock();
  resetLabelsMock();
  resetMockChanges();
}
