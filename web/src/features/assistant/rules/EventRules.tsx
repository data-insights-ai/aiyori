// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  RecordDetail,
  RecordStatus,
  Stack,
  StatusPill,
  Toolbar,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { DangerPanel, SideDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import {
  type EventRule,
  useDeleteEventRule,
  useEventRules,
  usePauseEventRule,
} from './eventRuleQueries';
import { NewEventRule } from './NewEventRule';
import { usePersonLookup } from '../../people/directory';

/**
 * A channel's event rules, which start an assistant without a mention or
 * remind the person concerned of an open item of the record: everyone
 * who reads the channel sees them, so its members know what starts an
 * assistant here; its owners and admins add one in a side dialog (manage),
 * and a row opens the rule, where they pause, resume and remove it. Other
 * screens hear of each change (event_rule.updated), so the list never polls.
 */
export function EventRules({ channelId, manage }: { channelId: string; manage: boolean }) {
  const { t } = useTranslation();
  const { data: rules, error, isPending } = useEventRules(channelId);
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = rules?.find((r) => r.id === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={error} />}
        title={t('eventRules.title')}
        note={t('eventRules.intro')}
        newLabel={t('eventRules.add')}
        onNew={manage ? creating.start : undefined}
        pending={isPending}
        empty={
          rules?.length === 0 && { title: t('eventRules.none'), body: t('eventRules.noneBody') }
        }
      >
        {rules?.map((r) => (
          <RuleRow
            key={r.id}
            rule={r}
            onOpen={() => {
              opened.open(r.id);
            }}
          />
        ))}
      </Collection>
      {open && <RuleDialog rule={open} onClose={opened.close} />}
      {creating.opened && <NewEventRule channelId={channelId} onClose={creating.close} />}
    </Stack>
  );
}

/** What a rule fires on, in words: its words, pattern and sender, or how
 * long a follow-up waits. */
function useRuleDetail(rule: EventRule): string {
  const { t } = useTranslation();
  const lookup = usePersonLookup();
  const name = (id: string) => lookup(id)?.displayName ?? t('eventRules.someone');
  const parts = [
    t(`eventRules.kind.${rule.kind}`),
    t('eventRules.by', { name: name(rule.assistantId) }),
    rule.words.length > 0 ? t('eventRules.wordsOf', { words: rule.words.join(', ') }) : '',
    rule.pattern ? t('eventRules.patternOf', { pattern: rule.pattern }) : '',
    rule.senderId ? t('eventRules.senderOf', { name: name(rule.senderId) }) : '',
    rule.afterMinutes ? t('eventRules.afterOf', { count: rule.afterMinutes }) : '',
  ];
  return parts.filter(Boolean).join(' · ');
}

function RuleRow({ rule, onOpen }: { rule: EventRule; onOpen: () => void }) {
  const { t } = useTranslation();
  return (
    <RecordRow title={rule.name} onOpen={onOpen}>
      <RecordDetail>{useRuleDetail(rule)}</RecordDetail>
      {rule.paused && (
        <RecordStatus>
          <StatusPill tone="neutral">{t('eventRules.paused')}</StatusPill>
        </RecordStatus>
      )}
    </RecordRow>
  );
}

/** One rule, opened from its row: what fires it and what it does; its
 * owners and admins pause, resume and remove it. */
function RuleDialog({ rule, onClose }: { rule: EventRule; onClose: () => void }) {
  const { t } = useTranslation();
  const detail = useRuleDetail(rule);
  const pause = usePauseEventRule(rule.channelId);
  const remove = useDeleteEventRule(rule.channelId);
  return (
    <SideDialog eyebrow={t('eventRules.eyebrow')} title={rule.name} lede={detail} onClose={onClose}>
      <Stack gap={16}>
        {rule.paused && (
          <div>
            <StatusPill tone="neutral">{t('eventRules.paused')}</StatusPill>
          </div>
        )}
        {rule.instruction && <p>{rule.instruction}</p>}
        {rule.manageable && (
          <Toolbar>
            <Button
              variant="secondary"
              loading={pause.isPending}
              onClick={() => {
                pause.mutate({ rule, paused: !rule.paused });
              }}
            >
              {t(rule.paused ? 'eventRules.resume' : 'eventRules.pause', { name: rule.name })}
            </Button>
          </Toolbar>
        )}
        <ErrorText error={pause.error} conflict={t('eventRules.changed')} />
        {rule.manageable && (
          <DangerPanel
            actions={[
              {
                title: t('eventRules.delete', { name: rule.name }),
                body: t('eventRules.deleteBody'),
                pending: remove.isPending,
                onClick: () => {
                  remove.mutate(rule.id, { onSuccess: onClose });
                },
              },
            ]}
          >
            <ErrorText error={remove.error} conflict={t('eventRules.changed')} />
          </DangerPanel>
        )}
      </Stack>
    </SideDialog>
  );
}
