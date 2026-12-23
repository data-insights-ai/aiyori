// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, RecordActions, RecordCard, RecordDetail } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { Collection } from '../../../ui/lists/collection';
import { useListTime } from '../../people/preferences';
import type { Workflow } from '../queries';
import { useResumeIn } from './actions';
import { useReason } from '../run';
import { useChannelName } from './describe';

type Pause = NonNullable<Workflow['pauses']>[number];

/**
 * Where a workspace workflow paused alone, for the admins who manage it:
 * each channel with why and since when, and Resume there, which leaves
 * its other channels as they are. Nothing while it paused nowhere.
 */
export function ChannelPauses({ workflow }: { workflow: Workflow }) {
  const { t } = useTranslation();
  const resume = useResumeIn(workflow);
  const pauses = workflow.pauses ?? [];
  if (!workflow.manageable || pauses.length === 0) return null;
  return (
    <Collection
      title={t('workflows.pauses.title')}
      heading={4}
      note={t('workflows.pauses.note')}
      error={<ErrorText error={resume.error} />}
    >
      {pauses.map((p) => (
        <PauseRow
          key={p.channelId}
          pause={p}
          busy={resume.isPending && resume.variables === p.channelId}
          onResume={() => {
            resume.mutate(p.channelId);
          }}
        />
      ))}
    </Collection>
  );
}

function PauseRow({
  pause,
  busy,
  onResume,
}: {
  pause: Pause;
  busy: boolean;
  onResume: () => void;
}) {
  const { t } = useTranslation();
  const name = useChannelName(pause.channelId) ?? '';
  const reason = useReason();
  const when = useListTime();
  return (
    <RecordCard layout="row" title={name}>
      <RecordDetail>
        {[reason(pause.reason), t('workflows.pauses.since', { when: when(pause.pausedAt) })].join(
          ' · ',
        )}
      </RecordDetail>
      <RecordActions>
        <Button
          variant="secondary"
          size="sm"
          loading={busy}
          onClick={onResume}
          aria-label={t('workflows.pauses.resumeIn', { channel: name })}
        >
          {t('workflows.pauses.resume')}
        </Button>
      </RecordActions>
    </RecordCard>
  );
}
