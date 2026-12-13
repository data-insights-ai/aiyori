// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { ComposerAction } from '../slots';
import { useSavedDraft } from './useSavedDraft';

/** Drafts in the composer: its text kept as the person's draft of that
 * place, and brought back when the person returns to it. */
export const draftAction: ComposerAction = function useDraftAction(context) {
  useSavedDraft(context.channelId, context.threadRootId, context.text, context.replaceText);
  return {};
};
