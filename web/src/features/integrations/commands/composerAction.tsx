// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useWorkspaceSettings } from '../../workspace';
import type { ComposerAction } from '../../slots';
import { CommandAnswer } from './CommandAnswer';
import type { CommandRun } from './commandQueries';
import { useComposerCommands } from './useComposerCommands';

/** Slash commands in the composer: the `/` menu, running the command a
 * text starts with instead of posting it, its private answer above the
 * composer and what went wrong under it. The composer waits for the
 * commands, so its `/` menu is complete from the first key. */
export const commandsAction: ComposerAction = function useCommandsAction(context) {
  const commands = useComposerCommands(
    context.channelId,
    context.threadRootId,
    context.localCommand,
  );
  return {
    ready: commands.ready,
    busy: commands.pending,
    completion: commands.completion,
    intercept: commands.run,
    top: (
      <CommandAnswer
        id={`${context.fieldId}-answer`}
        answer={commands.answer}
        onDismiss={commands.dismiss}
      />
    ),
    notes: <CommandError error={commands.error} ran={commands.ran} />,
  };
};

/** What went wrong with a command. /poll without a question or with too
 * few or too many options answers with its usage in the person's
 * language; any other refusal of its arguments (an option twice) shows
 * the general text for invalid input, as a client reads no problem's
 * detail. */
function CommandError({ error, ran }: { error: Error | null; ran: CommandRun | undefined }) {
  const { t } = useTranslation();
  const most = useWorkspaceSettings().data?.pollOptions;
  const usage = ran?.name === 'poll' && most !== undefined && !pollFits(ran.arguments ?? '', most);
  return (
    <ErrorText
      error={error}
      {...(usage ? { invalid: t('integrations.poll.usage', { most }) } : {})}
    />
  );
}

/** Whether /poll's arguments are a question and 2 to most options, parted
 * by "|" as the server parts them. */
function pollFits(args: string, most: number): boolean {
  const [question = '', ...rest] = args.split('|').map((p) => p.trim());
  const options = rest.filter((o) => o !== '').length;
  return question !== '' && options >= 2 && options <= most;
}
