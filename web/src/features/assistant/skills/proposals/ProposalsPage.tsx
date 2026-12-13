// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Notice,
  NoticeTitle,
  RecordDetail,
  RecordStatus,
  Stack,
  StatusPill,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useOpened } from '../../../../ui/lists/collection';
import { ErrorText } from '../../../../ui/ErrorText';
import { useNames } from '../../../people/directory';
import { visible } from '../..';
import { ProposalDialog, type Accepted } from './ProposalDialog';
import { useSkillProposals } from './proposalQueries';

/** /settings/ai/skill-proposals: the changes and new skills assistants
 * proposed that wait for the person, newest first; each opens for
 * comparing and deciding. */
export function SkillProposalsPage() {
  const { t } = useTranslation();
  const list = useSkillProposals();
  const opened = useOpened<string>();
  const name = useNames();
  const [accepted, setAccepted] = useState<Accepted | null>(null);
  const open = list.data?.find((p) => p.id === opened.opened);
  return (
    <Stack gap={16}>
      <div role="status">
        {accepted && (
          <Notice variant="line" tone={accepted.approved ? 'ok' : 'warn'}>
            <NoticeTitle>
              {t(
                accepted.approved ? 'skills.proposals.accepted' : 'skills.proposals.acceptedWaits',
                {
                  name: accepted.name,
                },
              )}
            </NoticeTitle>
          </Notice>
        )}
      </div>
      <Collection
        title={t('skills.proposals.title')}
        note={t('skills.proposals.intro')}
        pending={list.isPending}
        error={<ErrorText error={list.error} />}
        empty={
          list.data?.length === 0 && {
            title: t('skills.proposals.none'),
            body: t('skills.proposals.noneBody'),
          }
        }
      >
        {list.data?.map((p) => (
          <RecordRow
            key={p.id}
            title={visible(p.name)}
            onOpen={() => {
              setAccepted(null);
              opened.open(p.id);
            }}
          >
            <RecordDetail>
              {[
                t('skills.proposals.by', { assistant: name(p.assistantId) }),
                t(`skills.proposals.scope.${p.scope}`),
                visible(p.reason),
              ].join(' · ')}
            </RecordDetail>
            <RecordStatus>
              <StatusPill tone={p.skillId ? 'neutral' : 'warn'}>
                {t(p.skillId ? 'skills.proposals.change' : 'skills.proposals.new')}
              </StatusPill>
            </RecordStatus>
          </RecordRow>
        ))}
      </Collection>
      {open && (
        <ProposalDialog
          proposal={open}
          assistant={name(open.assistantId)}
          onAccepted={setAccepted}
          onClose={opened.close}
        />
      )}
    </Stack>
  );
}
