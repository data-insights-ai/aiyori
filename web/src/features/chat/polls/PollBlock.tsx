// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextField } from '@data-insights-ai/ui';
import { useQueryClient } from '@tanstack/react-query';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useTopic } from '../../../realtime/useTopic';
import { ErrorText } from '../../../ui/ErrorText';
import { ListStates } from '../../../ui/lists/listStates';
import { FormDialog } from '../../../ui/page/dialogs';
import { isMissing } from '../../../ui/page/missing';
import { useNames } from '../../people/directory';
import type { LiveBlockParams } from '../../slots';
import { messageQuery, useMessage } from '..';
import { PollMessage } from './PollMessage';
import { isPollParams, messageIn } from './pollParams';

/** The live block `poll`: a poll in a document, to vote on as in its
 * message. */
export function PollBlock({ params, channelId }: { params: LiveBlockParams; channelId: string }) {
  return isPollParams(params) ? <ShownPoll id={params.messageId} documentIn={channelId} /> : null;
}

function ShownPoll({ id, documentIn }: { id: string; documentIn: string }) {
  const { t } = useTranslation();
  const name = useNames();
  const { data: message, isPending, error } = useMessage(id);
  // The page follows the document's own channel.
  const elsewhere = message && message.channelId !== documentIn ? message.channelId : undefined;
  useTopic(elsewhere && `channel:${elsewhere}`, undefined, false);
  const gone = message !== undefined || isMissing(error);
  const interaction = message?.deleted ? undefined : message?.interaction;
  if (!message || !interaction?.poll)
    return (
      <>
        <ListStates pending={isPending} error={gone ? undefined : <ErrorText error={error} />} />
        {gone && <p>{t('chat.poll.live.gone')}</p>}
      </>
    );
  return (
    <PollMessage
      message={message}
      interaction={interaction}
      poll={interaction.poll}
      author={name(message.authorId)}
    />
  );
}

/** Asks for the poll a block shows, by the link of its message. */
export function PollSettings({
  params,
  onDone,
  onClose,
}: {
  params: LiveBlockParams | undefined;
  onDone: (params: LiveBlockParams) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const client = useQueryClient();
  const [link, setLink] = useState(
    params && isPollParams(params) ? `${window.location.origin}/messages/${params.messageId}` : '',
  );
  const [asked, setAsked] = useState<{ pending?: boolean; wrong?: boolean; error?: Error }>({});
  const submit = async () => {
    const messageId = messageIn(link);
    if (!messageId) {
      setAsked({ wrong: true });
      return;
    }
    setAsked({ pending: true });
    try {
      const message = await client.query(messageQuery(messageId));
      if (message.interaction?.poll) onDone({ messageId });
      else setAsked({ wrong: true });
    } catch (error) {
      setAsked({ error: error as Error });
    }
  };
  return (
    <FormDialog
      title={t('chat.poll.live.title')}
      submitLabel={t('chat.poll.live.show')}
      pending={asked.pending === true}
      canSubmit={link.trim() !== ''}
      onSubmit={() => {
        void submit();
      }}
      onClose={onClose}
    >
      <TextField
        id={`${id}-link`}
        label={t('chat.poll.live.link')}
        {...(asked.wrong
          ? { hint: t('chat.poll.live.wrong'), hintTone: 'error' as const }
          : { hint: t('chat.poll.live.hint') })}
        value={link}
        required
        onChange={(event) => {
          setLink(event.target.value);
          setAsked({});
        }}
      />
      {asked.error && isMissing(asked.error) ? (
        <p role="alert">{t('chat.poll.live.gone')}</p>
      ) : (
        <ErrorText error={asked.error ?? null} />
      )}
    </FormDialog>
  );
}
