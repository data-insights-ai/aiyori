// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { type Channel, useChannel } from '../../chat';
import { useMe } from '../../identity';
import { useHasCalendar } from '../../google';
import type { ComposerAction, ComposerContext } from '../../slots';
import { type Assistant, useAssistants } from '..';
import { DraftHelp } from './DraftHelp';
import { useDraftRevision } from './useDraftRevision';
import './drafthelp.css';

/** The assistants that may revise the person's draft, as the server picks
 * them: their own enabled ones, oldest first, then the organization's;
 * the first is the one that revises unless they choose another. */
function usable(all: readonly Assistant[], me: string | undefined): Assistant[] {
  const enabled = all.filter((a) => !a.disabled);
  const own = enabled
    .filter((a) => a.ownerId === me)
    .sort((a, b) => a.createdAt.localeCompare(b.createdAt));
  const shared = enabled.filter((a) => a.ownerId === undefined);
  const first = own.find((a) => a.default) ?? own[0] ?? shared.find((a) => a.default);
  const rest = [...own, ...shared].filter((a) => a !== first);
  return first ? [first, ...rest] : rest;
}

/** Why draft help does nothing here, as its menu says: assistants off,
 * or no draft yet and no calendar to ask. An end-to-end encrypted
 * conversation's composer runs no draft help at all (ADR 0006). */
function offReason(
  channel: Channel | undefined,
  text: string,
  calendar: boolean,
): string | undefined {
  if (channel?.assistantMode === 'off') return 'off';
  if (text.trim() === '' && !calendar) return 'empty';
  return undefined;
}

/** The status line's action: stop a revision that streams, undo one put
 * in, hide why there is none. */
const actionOf = { writing: 'stop', done: 'undo', problem: 'hide' } as const;

/**
 * Draft help in the composer: a tool in its "+" that
 * has the person's assistant revise the draft for them alone
 * (`reviseDraft`), and a line under the text while it revises, once it
 * put its revision in (with Undo), or why it did not. None for a person
 * without an assistant to use, nor for a guest, who lists none.
 */
export const draftHelpAction: ComposerAction = function useDraftHelpAction(context) {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  const channel = useChannel(context.channelId).data;
  const assistants = usable(useAssistants().data ?? [], me);
  const [picked, setPicked] = useState<string>();
  const revision = useDraftRevision(context);
  const calendar = useHasCalendar();
  const chosen = assistants.find((a) => a.id === picked)?.id ?? assistants[0]?.id;
  if (chosen === undefined) return {};
  const off = offReason(channel, context.text, calendar);
  return {
    error: revision.error,
    onSent: revision.forget,
    buttonOrder: 40,
    button: () => (
      <DraftHelp
        assistants={assistants}
        chosen={chosen}
        onChoose={setPicked}
        off={off === undefined ? undefined : t(`assistants.draftHelp.${off}`)}
        onOff={revision.tell}
        busy={revision.busy}
        onAsk={revision.start}
        calendar={calendar}
        empty={context.text.trim() === ''}
      />
    ),
    hint: <Status context={context} revision={revision} />,
  };
};

/** The line under the text while a revision streams, once it is in, or
 * why it is not, with what the person can do about it. */
function Status({
  context,
  revision,
}: {
  context: ComposerContext;
  revision: ReturnType<typeof useDraftRevision>;
}) {
  const { t } = useTranslation();
  const shown = revision.shown;
  if (shown.kind === 'idle') return null;
  const text =
    shown.kind === 'problem'
      ? shown.text
      : t(`assistants.draftHelp.${shown.kind}`, { name: revision.name });
  return (
    <p className="draft-help-status" role="status">
      {text}{' '}
      <Button
        type="button"
        variant="ghost"
        size="sm"
        onClick={() => {
          if (shown.kind === 'done') context.undo();
          revision.stop();
        }}
      >
        {t(`assistants.draftHelp.${actionOf[shown.kind]}`)}
      </Button>
    </p>
  );
}
