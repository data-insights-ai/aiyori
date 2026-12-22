// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeAction, NoticeText, NoticeTitle } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useMembers } from '../../chat';
import { usePeople, usePersonLookup } from '../../people/directory';
import type { ComposerAction } from '../../slots';
import { type AgentNotice, useAcknowledgeNotice, useAgentNotices } from '../queries';

/** The accounts a draft mentions, by their tokens (`<@id>`). */
function mentioned(text: string): string[] {
  return [...new Set([...text.matchAll(/<@([0-9a-f-]{36})>/g)].map((m) => m[1] ?? ''))];
}

/**
 * Before a draft asks an outside agent that is no member here for the
 * first time, or after its host changed, the composer names the host its
 * webhook sends to and that its calls are logged (docs/explanation/agents.md, "Askers are
 * told"); the message waits until the person read it and said so.
 */
export const agentNoticeAction: ComposerAction = function useAgentNotice(context) {
  const lookup = usePersonLookup();
  const members = useMembers(context.channelId).data;
  const outside = mentioned(context.text).filter(
    (id) => lookup(id)?.runtime === 'external' && !members?.some((m) => m.userId === id),
  );
  const due = useAgentNotices(outside)
    .map((q) => q.data)
    .filter((n): n is AgentNotice => n?.due === true);
  if (due.length === 0) return {};
  return { beforeSend: () => 'hold', top: <HostNotice notices={due} /> };
};

/** The notice of each agent's host, with the person's acknowledgement. */
function HostNotice({ notices }: { notices: readonly AgentNotice[] }) {
  const { t } = useTranslation();
  const people = usePeople();
  const acknowledge = useAcknowledgeNotice();
  return (
    <div role="status">
      {notices.map((n) => {
        const name = people(n.agentId).displayName;
        return (
          <Notice key={n.agentId} variant="line" tone="warn">
            <NoticeTitle>
              {t(n.shownHost ? 'invocations.notice.changed' : 'invocations.notice.first', {
                name,
                host: n.host,
              })}
            </NoticeTitle>
            <NoticeText>{t('invocations.notice.body')}</NoticeText>
            <NoticeAction>
              <Button
                variant="secondary"
                aria-label={t('invocations.notice.understoodFor', { name })}
                loading={acknowledge.isPending}
                onClick={() => {
                  acknowledge.mutate({ agentId: n.agentId, host: n.host });
                }}
              >
                {t('invocations.notice.understood')}
              </Button>
            </NoticeAction>
          </Notice>
        );
      })}
      <ErrorText error={acknowledge.error} />
    </div>
  );
}
