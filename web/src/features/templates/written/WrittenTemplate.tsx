// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ProblemError } from '../../../api/problem';
import { ErrorText } from '../../../ui/ErrorText';
import { SaveProblem } from '../../../ui/page/conflict';
import { ConfirmedRemoval, SideDialog } from '../../../ui/page/dialogs';
import { SettingsSection, useSettingsDraft } from '../../../ui/page/settings';
import { useMe } from '../../identity';
import { useListTime } from '../../people/preferences';
import { type Template, useTemplate, useViewer } from '../queries';
import { useTemplateTexts } from '../texts';
import { useAuthorName } from './author';
import { DefinitionError } from './DefinitionError';
import { DefinitionFields } from './DefinitionFields';
import { type TemplateScope, useDeleteTemplate, useUpdateTemplate } from './queries';
import { ScopeChoice, writableScopes } from './ScopeChoice';

/** A written template opened by who may change it: who sees it, its
 * texts, changed with Edit, and its deletion. */
export function WrittenTemplate({
  template,
  onClose,
}: {
  template: Template;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  // The version now: an edit made on it, or by someone else, moves it on.
  const query = useTemplate(template.id);
  const now = query.data ?? template;
  const texts = useTemplateTexts()(now.definition.texts);
  const remove = useDeleteTemplate(template);
  return (
    <SideDialog
      size="lg"
      eyebrow={t('templates.eyebrow')}
      title={texts.title}
      lede={texts.summary}
      onClose={onClose}
    >
      <Stack gap={24}>
        <Content template={now} reload={query.refetch} />
        <ConfirmedRemoval
          title={t('templates.written.delete')}
          body={t('templates.written.deleteBody')}
          confirmLabel={t('templates.written.delete')}
          pending={remove.isPending}
          error={<ErrorText error={remove.error} />}
          remove={(close) => {
            remove.mutate(undefined, {
              onSuccess: () => {
                close();
                onClose();
              },
            });
          }}
        />
      </Stack>
    </SideDialog>
  );
}

const draftOf = (template: Template) => ({
  scope: template.scope ?? 'workspace',
  definition: template.definition,
});
type Draft = ReturnType<typeof draftOf>;

/** The change from the version read: the scope only where it is another,
 * as an admin does not name it for someone else's template. */
const changeOf = ({ scope, definition }: Draft, base: Template) => ({
  version: base.version,
  definition,
  ...(scope === base.scope ? {} : { scope }),
});

function Content({
  template,
  reload,
}: {
  template: Template;
  reload: () => Promise<{ data?: Template | undefined }>;
}) {
  const { t } = useTranslation();
  const mine = useMe().data?.id === template.authorId;
  const save = useUpdateTemplate(template.id);
  const { draft, set, restart, section } = useSettingsDraft(template, draftOf, changeOf, save);
  const viewer = useViewer();
  // Its present scope stays, whatever the policy lets one write now.
  const scopes = (['person', 'workspace'] as TemplateScope[]).filter(
    (s) => s === template.scope || writableScopes(viewer).includes(s),
  );
  const stale = save.error instanceof ProblemError && save.error.is('version-stale');
  return (
    <SettingsSection
      title={t('templates.written.content')}
      facts={<Facts template={template} />}
      {...section}
    >
      <Stack gap={24}>
        {mine && (
          <ScopeChoice
            scopes={scopes}
            value={draft.scope}
            onChange={(scope) => {
              set({ scope });
            }}
          />
        )}
        <DefinitionFields
          definition={draft.definition}
          onChange={(definition) => {
            set({ definition });
          }}
        />
        {stale ? (
          <SaveProblem
            error={save.error}
            conflict={t('templates.written.conflict')}
            invalid={t('templates.written.invalid')}
            reload={reload}
            restart={restart}
          />
        ) : (
          <DefinitionError error={save.error} />
        )}
      </Stack>
    </SettingsSection>
  );
}

function Facts({ template }: { template: Template }) {
  const { t } = useTranslation();
  const author = useAuthorName();
  const when = useListTime();
  return (
    <FactList>
      <Fact label={t('templates.written.scope')}>
        {t(`templates.written.scopeName.${template.scope ?? 'workspace'}`)}
      </Fact>
      <Fact label={t('templates.written.author')}>{author(template.authorId)}</Fact>
      <Fact label={t('templates.written.version')}>{template.version}</Fact>
      {template.updatedAt && (
        <Fact label={t('templates.written.updatedAt')}>{when(template.updatedAt)}</Fact>
      )}
    </FactList>
  );
}
