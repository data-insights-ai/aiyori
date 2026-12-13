// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, TextLink } from '@data-insights-ai/ui';
import { useMutation } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import { ErrorText } from '../../ui/ErrorText';
import './linkPreviews.css';
import { type Message, useChannelChanged } from '../chat';
import { usePreferenceValues } from '../people/preferences';

/** What the pages a message links to say of themselves (title, site,
 * description), fetched by the server: text only, no image, so reading
 * a message tells no outside site anything. Its author takes a preview
 * off; the API lets the channel's owners and admins too. Hidden for one
 * who turned link previews off in their preferences. */
export function LinkPreviews({ message, mine }: { message: Message; mine: boolean }) {
  const { t } = useTranslation();
  const remove = useRemovePreview(message);
  const shown = usePreferenceValues().linkPreviews;
  if (!shown || !message.previews?.length) return null;
  return (
    <>
      <ul className="link-cards" aria-label={t('previews.label')}>
        {message.previews.map((p) => (
          <li key={p.position} className="link-card">
            <div className="link-card-text">
              {p.siteName && <span className="link-preview-site">{p.siteName}</span>}
              <TextLink href={p.url} target="_blank" rel="noopener noreferrer">
                {p.title}
              </TextLink>
              {p.description && <p className="link-preview-description">{p.description}</p>}
            </div>
            {mine && (
              <Button
                variant="ghost"
                size="sm"
                iconOnly
                aria-label={t('previews.remove', { title: p.title })}
                loading={remove.isPending && remove.variables === p.position}
                onClick={() => {
                  remove.mutate(p.position);
                }}
              >
                <X aria-hidden />
              </Button>
            )}
          </li>
        ))}
      </ul>
      <ErrorText error={remove.error} />
    </>
  );
}

function useRemovePreview(message: Message) {
  const changed = useChannelChanged();
  return useMutation({
    mutationFn: async (position: number) => {
      const { error, response } = await api.DELETE('/messages/{messageId}/previews/{position}', {
        params: { path: { messageId: message.id, position } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => changed(message.channelId, message.threadRootId),
  });
}
