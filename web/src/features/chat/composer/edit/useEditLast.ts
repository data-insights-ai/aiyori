// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type InfiniteData, useQueryClient } from '@tanstack/react-query';

import type { components } from '../../../../api/schema.gen';
import { useMe } from '../../../identity';
import { useWorkspaceSettings } from '../../../workspace';
import { composerPlace, requestEdit, authorRights } from '../../actions';
import { chatKeys } from '../..';
import { editFrom } from './EditForm';

type Pages = InfiniteData<components['schemas']['MessageList']>;

/**
 * The up arrow in an empty composer: asks the list beside it to edit the
 * person's newest message there, the channel's or the thread's, from what
 * is loaded. Nothing happens (false) when that message is deleted, has no
 * text, is an assistant's answer or is past the workspace's edit window,
 * so the key moves the caret as usual. `fieldId` is the composer's text,
 * which gets the focus back.
 */
export function useEditLast(channelId: string, threadRootId: string | undefined, fieldId: string) {
  const queryClient = useQueryClient();
  const me = useMe().data?.id;
  const settings = useWorkspaceSettings().data;
  return (): boolean => {
    const key =
      threadRootId === undefined ? chatKeys.messages(channelId) : chatKeys.replies(threadRootId);
    const newestFirst = queryClient.getQueryData<Pages>(key)?.pages.flatMap((p) => p.items) ?? [];
    // A system line (joined, renamed) is no message of theirs to edit.
    const last = newestFirst.find((m) => m.authorId === me && m.system === undefined);
    if (!last || last.deleted || last.markdown === '' || last.answer !== undefined) return false;
    if (settings && !authorRights(last, settings, false).edit) return false;
    editFrom(last.id, fieldId);
    requestEdit(composerPlace(channelId, threadRootId), last.id);
    return true;
  };
}
