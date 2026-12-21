// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Loading,
  ProposalActions,
  ProposalAnswer,
  ProposalNote,
  ProposalPanel,
  ProposalQuestion,
  Stack,
  TagList,
  StatusPill,
  TextArea,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { RemovePanel, SideDialog } from '../../../../ui/page/dialogs';
import { ErrorText } from '../../../../ui/ErrorText';
import { visible } from '../..';
import { base64, SkillRefusal, SkillRefused } from '..';
import { changeOf, FileChange, textOf } from './FileChange';
import {
  type ProposalDetails,
  type ProposalFile,
  type SkillProposal,
  useAcceptSkillProposal,
  useRejectSkillProposal,
  useSkillProposal,
} from './proposalQueries';
import './proposals.css';

/** The skill as an accepted proposal wrote it. */
export interface Accepted {
  name: string;
  approved: boolean;
}

/** One proposal, opened from its row: what the assistant gives as its
 * reason, every file compared with the skill now, and the decision:
 * accept as proposed, edit the text files and accept, or reject. All of
 * it came from a run and shows as data, hidden characters as their code. */
export function ProposalDialog({
  proposal,
  assistant,
  onAccepted,
  onClose,
}: {
  proposal: SkillProposal;
  assistant: string;
  onAccepted: (a: Accepted) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const details = useSkillProposal(proposal.id);
  const reject = useRejectSkillProposal(proposal.id);
  const name = visible(proposal.name);
  return (
    <SideDialog
      size="lg"
      eyebrow={t('skills.proposals.eyebrow')}
      title={name}
      lede={t('skills.proposals.by', { agent: assistant })}
      onClose={onClose}
    >
      <Stack gap={24}>
        <TagList>
          <StatusPill tone={proposal.skillId ? 'neutral' : 'warn'}>
            {t(proposal.skillId ? 'skills.proposals.change' : 'skills.proposals.new')}
          </StatusPill>
          <StatusPill tone="neutral">{t(`skills.proposals.scope.${proposal.scope}`)}</StatusPill>
        </TagList>
        <ErrorText error={details.error} />
        {details.isPending && <Loading label={t('skills.proposals.loading')} />}
        {details.data && (
          <Decision
            proposal={proposal}
            details={details.data}
            onAccepted={(a) => {
              onAccepted(a);
              onClose();
            }}
          />
        )}
        <RemovePanel
          title={t('skills.proposals.rejectTitle')}
          body={t('skills.proposals.rejectBody')}
          label={t('skills.proposals.reject', { name })}
          remove={reject}
          onRemoved={onClose}
        >
          <ErrorText error={reject.error} />
        </RemovePanel>
      </Stack>
    </SideDialog>
  );
}

/** The comparison and the accepting; editing turns each proposed text
 * file into a field, and accepting then sends every file of the skill. */
function Decision({
  proposal,
  details,
  onAccepted,
}: {
  proposal: SkillProposal;
  details: ProposalDetails;
  onAccepted: (a: Accepted) => void;
}) {
  const { t } = useTranslation();
  const accept = useAcceptSkillProposal(proposal.id);
  const [edits, setEdits] = useState<Record<string, string> | null>(null);
  const proposed = details.files.filter((f) => f.proposed !== undefined);
  const submit = async () => {
    const files = edits
      ? await Promise.all(
          proposed.map(async (f) => ({
            path: f.path,
            content:
              edits[f.path] === undefined
                ? (f.proposed ?? '')
                : await base64(new Blob([edits[f.path] ?? ''])),
          })),
        )
      : undefined;
    accept.mutate(
      {
        ...(details.skillDigest ? { skillDigest: details.skillDigest } : {}),
        ...(files ? { files } : {}),
      },
      {
        onSuccess: (v) => {
          onAccepted({ name: v.skill.name, approved: v.skill.approved });
        },
      },
    );
  };
  return (
    <Stack gap={24}>
      <ProposalPanel
        label={t('skills.proposals.panel')}
        heading={3}
        whyLabel={t('skills.proposals.why')}
        defaultWhyOpen
      >
        <ProposalQuestion>
          {t(
            proposal.skillId ? 'skills.proposals.questionChange' : 'skills.proposals.questionNew',
            {
              name: visible(proposal.name),
            },
          )}
        </ProposalQuestion>
        <ProposalAnswer>
          <bdi>{visible(proposal.reason)}</bdi>
        </ProposalAnswer>
        <ProposalNote>{t('skills.proposals.untrusted')}</ProposalNote>
        <ProposalActions>
          <Button
            variant="secondary"
            onClick={() => {
              setEdits(edits ? null : {});
            }}
          >
            {t(edits ? 'skills.proposals.discardEdits' : 'skills.proposals.edit')}
          </Button>
          <Button loading={accept.isPending} onClick={() => void submit()}>
            {t(edits ? 'skills.proposals.acceptEdited' : 'skills.proposals.accept')}
          </Button>
        </ProposalActions>
      </ProposalPanel>
      {accept.error instanceof SkillRefused ? (
        <SkillRefusal error={accept.error} />
      ) : (
        <ErrorText error={accept.error} conflict={t('skills.proposals.conflict')} />
      )}
      <Changes files={details.files} edits={edits} onEdit={setEdits} />
    </Stack>
  );
}

/** Every file the proposal changes, compared, or while the person edits,
 * each proposed text file as a field. */
function Changes({
  files,
  edits,
  onEdit,
}: {
  files: ProposalFile[];
  edits: Record<string, string> | null;
  onEdit: (edits: Record<string, string>) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const unchanged = files.filter((f) => changeOf(f) === 'unchanged').length;
  return (
    <section aria-labelledby={`${id}-files`}>
      <Stack gap={16}>
        <h3 id={`${id}-files`}>{t('skills.proposals.files')}</h3>
        {edits
          ? files
              .filter((f) => typeof textOf(f.proposed) === 'string')
              .map((f) => (
                <TextArea
                  key={f.path}
                  id={`${id}-${f.path}`}
                  label={t('skills.proposals.editLabel', { path: visible(f.path) })}
                  value={edits[f.path] ?? textOf(f.proposed) ?? ''}
                  onChange={(event) => {
                    onEdit({ ...edits, [f.path]: event.target.value });
                  }}
                  rows={12}
                />
              ))
          : files
              .filter((f) => changeOf(f) !== 'unchanged')
              .map((f) => <FileChange key={f.path} file={f} />)}
        {unchanged > 0 && (
          <p className="hint">{t('skills.proposals.unchangedFiles', { count: unchanged })}</p>
        )}
      </Stack>
    </section>
  );
}
