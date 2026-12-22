// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { useCommandAnswer, useDismissCommandAnswer } from '../../assistant';
import { sameAccount } from '../../identity';
import { useRunCommand } from './commandQueries';
import type { LocalCommand, SlashCompletion } from '../../slots';
import { useSlashMenu } from './slashMenu';

type CommandResult = components['schemas']['CommandResult'];

/** A command's answer that only the caller sees: its text, and for an
 * assistant's command who answers and why it gave none. `writing` while
 * the assistant's text still streams; `gone` once it is no longer kept. */
export type PrivateCommandAnswer = Pick<CommandResult, 'agentId' | 'problem' | 'answerId'> & {
  markdown: string;
  writing?: boolean;
  gone?: boolean;
};

/** The private result of a command; an assistant's names its answer. */
type PrivateResult = Pick<CommandResult, 'agentId' | 'problem' | 'answerId' | 'markdown'>;

/**
 * What a composer needs for slash commands: the `/` menu (`completion`),
 * whether the commands are known yet (`ready`), and `run`, which runs the
 * command a text starts with and reports whether there was one. A private
 * answer is kept in `answer` until `dismiss`. A built-in the browser
 * runs itself through another API operation (`/remind` sets a reminder)
 * comes from `local`, by name, and gets the arguments.
 */
export function useComposerCommands(
  channelId: string,
  threadRootId: string | undefined,
  local: (name: string) => LocalCommand | null | undefined,
) {
  const { t } = useTranslation();
  const mutation = useRunCommand(channelId);
  const menu = useSlashMenu(channelId, (name) => local(name) === null);
  const [result, setResult] = useState<PrivateResult>();
  const answer = useShownAnswer(result);
  const dismissal = useDismissCommandAnswer();

  const run = (text: string, onDone: () => void): boolean => {
    const command = menu.match(text);
    if (!command) return false;
    const runHere = local(command.name);
    if (runHere) {
      runHere(command.arguments, onDone);
      return true;
    }
    // Its clean-up runs also once the person looks elsewhere, or the text
    // that ran would wait in the composer (mutate()'s own callbacks do not).
    sameAccount(
      mutation.mutateAsync({ ...command, ...(threadRootId === undefined ? {} : { threadRootId }) }),
    ).then(
      (done) => {
        setResult(done.visibility === 'private' ? done : undefined);
        onDone();
      },
      () => undefined, // shown as the mutation's error
    );
    return true;
  };

  return {
    ready: menu.ready,
    completion: {
      label: t('integrations.menu.label'),
      count: (n: number) => t('integrations.menu.count', { count: n }),
      suggest: menu.suggest,
    } satisfies SlashCompletion,
    run,
    pending: mutation.isPending,
    error: mutation.error,
    /** The command that ran last, whose error `error` is. */
    ran: mutation.variables,
    answer,
    dismiss: () => {
      if (result?.answerId !== undefined) dismissal.mutate(result.answerId);
      setResult(undefined);
    },
  };
}

/** What a private result shows: its own text, or the streamed answer it
 * names as fetched so far. */
function useShownAnswer(result: PrivateResult | undefined): PrivateCommandAnswer | undefined {
  const streamed = useCommandAnswer(result?.answerId);
  if (!result) return undefined;
  const by = result.agentId === undefined ? {} : { agentId: result.agentId };
  if (result.answerId === undefined) {
    const problem = result.problem === undefined ? {} : { problem: result.problem };
    return { markdown: result.markdown ?? '', ...by, ...problem };
  }
  const a = streamed.data;
  if (a === null) return { markdown: '', ...by, gone: true };
  return {
    markdown: a?.markdown ?? '',
    ...by,
    answerId: result.answerId,
    ...(a?.problem === undefined ? {} : { problem: a.problem }),
    writing: a === undefined || a.state === 'writing',
  };
}
