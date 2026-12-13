// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  EmptyState,
  Loading,
  RecordActions,
  RecordCard,
  RecordDetail,
} from '@data-insights-ai/ui';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';

import { useListTime } from '../../people/preferences';

import { ErrorText } from '../../../ui/ErrorText';
import {
  type AssistantTask,
  useAssistantTasks,
  useCancelAssistantTask,
} from './assistantTaskQueries';
import { usePlaceName } from '../../chat';
import { useExcerpt } from '../../chat/markdown';
import { useNames } from '../../people/directory';

/** What assistants do later: the follow-ups, recurring tasks and long jobs
 * they keep for the person, or, with assistantId, every one of an
 * assistant its owner or an admin manages; each can be canceled. */
export function AssistantTasks({ assistantId }: { assistantId?: string }) {
  const { t } = useTranslation();
  const tasks = useAssistantTasks(assistantId);
  const cancel = useCancelAssistantTask();
  if (tasks.isPending) return <Loading label={t('ui.loading')} />;
  return (
    <>
      <ErrorText error={tasks.error ?? cancel.error} />
      {tasks.data?.length === 0 && (
        <EmptyState
          title={t('schedule.assistantTasks.empty')}
          body={t('schedule.assistantTasks.emptyBody')}
        />
      )}
      {tasks.data?.map((task) => (
        <TaskItem
          key={task.id}
          task={task}
          showAssistant={assistantId === undefined}
          busy={cancel.isPending && cancel.variables === task.id}
          onCancel={() => {
            cancel.mutate(task.id);
          }}
        />
      ))}
    </>
  );
}

function TaskItem({
  task,
  showAssistant,
  busy,
  onCancel,
}: {
  task: AssistantTask;
  showAssistant: boolean;
  busy: boolean;
  onCancel: () => void;
}) {
  const { t } = useTranslation();
  const name = useNames();
  const excerpt = useExcerpt();
  const title = taskTitle(task, t, name, excerpt);
  const by = showAssistant ? t('schedule.assistantTasks.by', { name: name(task.assistantId) }) : '';
  return (
    <RecordCard layout="row" title={title}>
      <RecordDetail>
        {[t(`schedule.assistantTasks.kind.${task.kind}`), by, useWhen(task)]
          .filter(Boolean)
          .join(' · ')}
      </RecordDetail>
      <RecordActions>
        <Button
          variant="secondary"
          size="sm"
          loading={busy}
          disabled={task.canceled}
          onClick={onCancel}
          aria-label={t('schedule.assistantTasks.cancelOf', { title })}
        >
          {t(
            task.canceled ? 'schedule.assistantTasks.canceling' : 'schedule.assistantTasks.cancel',
          )}
        </Button>
      </RecordActions>
    </RecordCard>
  );
}

/** When a task runs, how often, and where; a long job's last progress. */
function useWhen(task: AssistantTask): string {
  const { t } = useTranslation();
  const excerpt = useExcerpt();
  const listTime = useListTime();
  const placeName = usePlaceName();
  const parts: string[] = [];
  if (task.runAt)
    parts.push(
      t('schedule.assistantTasks.next', {
        when: listTime(task.runAt),
      }),
    );
  if (task.repeat) parts.push(t(`schedule.assistantTasks.repeat.${task.repeat}`));
  if (task.channelId)
    parts.push(t('schedule.assistantTasks.in', { place: placeName(task.channelId) }));
  if (task.status) parts.push(excerpt(task.status));
  return parts.join(' · ');
}

/** A task's title: its instruction or tool, or for another person's item
 * withheld from the caller only whose it is. */
function taskTitle(
  task: AssistantTask,
  t: TFunction,
  name: (id: string) => string,
  excerpt: (text: string) => string,
): string {
  if (task.withheld) return t('schedule.assistantTasks.withheld', { name: name(task.userId) });
  if (task.kind === 'connector') return task.tool ?? '';
  return excerpt(task.instruction ?? '');
}
