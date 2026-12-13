// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ErrorText } from '../../../ui/ErrorText';
import type { ComposerAction } from '../../slots';
import { CommandAnswer } from './CommandAnswer';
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
    notes: <ErrorText error={commands.error} />,
  };
};
