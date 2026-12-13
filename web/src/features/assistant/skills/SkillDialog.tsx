// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Disclosure,
  Loading,
  Stack,
  StatusPill,
  TagList,
  Toolbar,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import {
  type Skill,
  useApproveSkill,
  useDeleteSkill,
  useReplaceSkillFiles,
  useSkill,
} from './skillQueries';
import { RemovePanel, FormDialog, SideDialog } from '../../../ui/page/dialogs';
import { SkillFileFields, SkillRefusal, useSkillFiles } from './SkillUpload';
import '../assistant.css';

/** One skill, opened from its row: whom it belongs to, what it may do,
 * its files and instructions to review, approval for whoever may give
 * it, new files for whoever may replace them, and deletion. */
export function SkillDialog({
  skill,
  owner,
  onClose,
}: {
  skill: Skill;
  owner?: string | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const remove = useDeleteSkill(skill.id);
  const [replacing, setReplacing] = useState(false);
  return (
    <SideDialog
      size="lg"
      eyebrow={t('skills.eyebrow')}
      title={skill.name}
      lede={[owner, skill.description].filter(Boolean).join(' · ')}
      onClose={onClose}
    >
      <Stack gap={24}>
        <SkillPills skill={skill} />
        {skill.canReplace && (
          <Toolbar>
            <Button
              variant="secondary"
              onClick={() => {
                setReplacing(true);
              }}
            >
              {t('skills.replace', { name: skill.name })}
            </Button>
          </Toolbar>
        )}
        <Review skill={skill} />
        <RemovePanel
          title={t('skills.deleteTitle')}
          body={t('skills.deleteBody')}
          label={t('skills.delete', { name: skill.name })}
          remove={remove}
          onRemoved={onClose}
        >
          <ErrorText error={remove.error} />
        </RemovePanel>
      </Stack>
      {replacing && (
        <Replace
          skill={skill}
          onClose={() => {
            setReplacing(false);
          }}
        />
      )}
    </SideDialog>
  );
}

/** What the skill may do: its state, network, API and scripts, and
 * where it came from. */
function SkillPills({ skill }: { skill: Skill }) {
  const { t } = useTranslation();
  return (
    <TagList>
      <SkillState skill={skill} />
      <StatusPill tone="neutral">
        {skill.network === 'internet' ? t('skills.internet') : t('skills.offline')}
      </StatusPill>
      {skill.api === 'read' && <StatusPill tone="warn">{t('skills.readsApi')}</StatusPill>}
      {skill.scripts && <StatusPill tone="warn">{t('skills.scripts')}</StatusPill>}
      {skill.scripts && (
        <StatusPill tone="neutral">
          {t('skills.resources', {
            cpu: skill.resources.cpuMillis / 1000,
            memory: skill.resources.memoryMiB,
            seconds: skill.resources.timeoutSeconds,
          })}
        </StatusPill>
      )}
      {skill.source && <StatusPill tone="neutral">{t('skills.fromConnector')}</StatusPill>}
    </TagList>
  );
}

/** Whether the skill is approved or waits, and for whom. */
export function SkillState({ skill }: { skill: Skill }) {
  const { t } = useTranslation();
  if (skill.approved) return <StatusPill tone="ok">{t('skills.approved')}</StatusPill>;
  return (
    <StatusPill tone="warn">
      {skill.needsAdmin && !skill.canApprove ? t('skills.pendingAdmin') : t('skills.pending')}
    </StatusPill>
  );
}

/** The files and instructions, loaded once opened, and the approval of
 * exactly what was shown. */
function Review({ skill }: { skill: Skill }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(!skill.approved && skill.canApprove);
  const details = useSkill(skill.id, open);
  const approve = useApproveSkill(skill.id);
  const shown = details.data?.skill;
  return (
    <Disclosure
      title={t('skills.review', { name: skill.name })}
      headingLevel={3}
      open={open}
      onOpenChange={setOpen}
    >
      <Stack gap={16}>
        <ErrorText error={details.error} />
        {details.isPending && <Loading label={t('skills.loading')} />}
        {details.data && (
          <>
            <p className="hint">{t('skills.digest', { digest: details.data.skill.digest })}</p>
            <h4>{t('skills.files')}</h4>
            <ul>
              {details.data.files.map((f) => (
                <li key={f.path}>
                  <code>{f.path}</code> ({f.size} B)
                </li>
              ))}
            </ul>
            <h4>{t('skills.body')}</h4>
            <pre className="skill-body">{details.data.body}</pre>
          </>
        )}
        {shown?.canApprove && (
          <Toolbar align="end">
            <Button
              loading={approve.isPending}
              onClick={() => {
                approve.mutate(shown.digest);
              }}
            >
              {t('skills.approve', { name: skill.name })}
            </Button>
          </Toolbar>
        )}
        <ErrorText error={approve.error} conflict={t('skills.conflict')} />
      </Stack>
    </Disclosure>
  );
}

/** New files for the skill, in a dialog over it; the skill waits for
 * approval again. */
function Replace({ skill, onClose }: { skill: Skill; onClose: () => void }) {
  const { t } = useTranslation();
  const replace = useReplaceSkillFiles(skill.id);
  const files = useSkillFiles();
  return (
    <FormDialog
      eyebrow={skill.name}
      title={t('skills.replace', { name: skill.name })}
      lede={t('skills.replaceIntro')}
      submitLabel={t('skills.upload')}
      pending={replace.isPending}
      canSubmit={files.ready}
      onSubmit={() => {
        void files.read()?.then((upload) => {
          replace.mutate(upload, { onSuccess: onClose });
        });
      }}
      onClose={onClose}
    >
      <SkillFileFields files={files} />
      <SkillRefusal error={replace.error} />
    </FormDialog>
  );
}
