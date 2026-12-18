// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChartBar } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { PickerTool } from '../../../ui/composerTools';
import { useMe } from '../../identity';
import type { ComposerAction } from '../../slots';
import { useWorkspaceSettings } from '../../workspace';
import { PollDialog } from './PollDialog';

/** The most options of a poll when the workspace names none (the API's). */
const ceiling = 20;

/** Whether the workspace lets the signed-in person create polls
 * (pollCreation), as the server holds a poll to it. */
function useMayCreatePolls(): boolean {
  const me = useMe().data;
  const settings = useWorkspaceSettings().data;
  if (!me || !settings) return false;
  return settings.pollCreation !== 'admins' || me.role === 'admin';
}

/** "Poll…" in the composer's "+", among what adds content, for a person
 * who may create polls: it opens the dialog that posts one where the
 * composer writes. An end-to-end encrypted channel runs no such action
 * (sealedComposerActions): its sealed polls come with their own tool. */
export const pollAction: ComposerAction = function usePollAction(context) {
  const { t } = useTranslation();
  const may = useMayCreatePolls();
  const most = useWorkspaceSettings().data?.pollOptions ?? ceiling;
  if (!may || context.external) return {};
  return {
    buttonOrder: 18,
    button: () => (
      <PickerTool
        label={t('chat.pollDialog.tool')}
        icon={<ChartBar aria-hidden />}
        picker={({ onClose, onDone }) => (
          <PollDialog
            channelId={context.channelId}
            thread={
              context.threadRootId === undefined
                ? undefined
                : { rootId: context.threadRootId, alsoInChannel: context.alsoInChannel }
            }
            most={most}
            onClose={onClose}
            onDone={onDone}
          />
        )}
      />
    ),
  };
};
