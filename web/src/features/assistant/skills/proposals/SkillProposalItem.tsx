// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  StatusPill,
  toast,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { useKeptState } from '../../../../ui/keptState';

import type { Proposal } from '../../../notify';
import { useNames } from '../../../people/directory';
import { visible } from '../..';
import { ProposalDialog } from './ProposalDialog';
import type { SkillProposal } from './proposalQueries';

/** A change or a new skill an assistant proposes, in Waiting for you:
 * what and why in a line, and Review, which opens it for comparing and
 * deciding. */
export function SkillProposalItem({ proposal }: { proposal: Proposal }) {
  const { t } = useTranslation();
  const p = proposal.details as unknown as SkillProposal;
  const name = useNames();
  // Kept beyond the item: the phone and desk layouts mount it anew as a
  // window resizes or a phone turns.
  const [open, setOpen] = useKeptState<boolean>(`waiting.skill.${proposal.id}`);
  const title = visible(p.name);
  return (
    <section aria-label={title}>
      <Notice tone="neutral">
        <NoticeText>
          <NoticeTitle>
            {title}{' '}
            <StatusPill tone={p.skillId ? 'neutral' : 'warn'}>
              {t(p.skillId ? 'skills.proposals.change' : 'skills.proposals.new')}
            </StatusPill>
          </NoticeTitle>
          <NoticeBody>
            {[
              t('skills.proposals.by', { assistant: name(p.assistantId) }),
              t(`skills.proposals.scope.${p.scope}`),
              visible(p.reason),
            ].join(' · ')}
          </NoticeBody>
        </NoticeText>
        <NoticeAction>
          <Button
            variant="secondary"
            onClick={() => {
              setOpen(true);
            }}
          >
            {t('skills.proposals.open', { name: title })}
          </Button>
        </NoticeAction>
      </Notice>
      {open && (
        <ProposalDialog
          proposal={p}
          assistant={name(p.assistantId)}
          onAccepted={(a) => {
            toast({
              title: t(
                a.approved ? 'skills.proposals.accepted' : 'skills.proposals.acceptedWaits',
                { name: a.name },
              ),
            });
          }}
          onClose={() => {
            setOpen(undefined);
          }}
        />
      )}
    </section>
  );
}
