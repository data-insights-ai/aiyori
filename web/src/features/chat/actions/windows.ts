// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMe } from '../../identity';
import { type WorkspaceSettings, useWorkspaceSettings } from '../../workspace';
import { type Message, useChannel } from '..';

/** Whether minutes (0: no window) have passed since the message was posted. */
export function withinWindow(message: Message, minutes: number, now = Date.now()): boolean {
  return minutes === 0 || now - new Date(message.createdAt).getTime() <= minutes * 60_000;
}

/** What the author may still do with their message under the workspace's
 * edit and delete windows. The channel's owners and admins moderate, so they
 * delete at any time, as the server lets them. */
export function authorRights(
  message: Message,
  settings: Pick<WorkspaceSettings, 'editWindowMinutes' | 'deleteWindowMinutes'>,
  moderates: boolean,
  now = Date.now(),
): { edit: boolean; remove: boolean } {
  return {
    // A sealed message is edited in no browser yet: the edit form would
    // hand the server text (ADR 0006).
    edit:
      message.ciphertext === undefined && withinWindow(message, settings.editWindowMinutes, now),
    remove: moderates || withinWindow(message, settings.deleteWindowMinutes, now),
  };
}

/** authorRights for the caller. The server holds the same rules, so this
 * only hides what it would refuse. */
export function useAuthorRights(message: Message): { edit: boolean; remove: boolean } {
  const settings = useWorkspaceSettings().data;
  const admin = useMe().data?.role === 'admin';
  const owner = useChannel(message.channelId).data?.role === 'owner';
  if (!settings) return { edit: message.ciphertext === undefined, remove: true };
  return authorRights(message, settings, admin || owner);
}
