// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Select, TextField } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { languages } from '../../../i18n/i18n';
import { LogoFact, useLogoChange } from './LogoField';
import type { WorkspaceChange, WorkspaceSettings } from '..';
import { useWorkspaceDraft, WorkspaceSettingsSection } from './SettingsForm';

/** Every IANA zone the browser knows, with the current one kept should the
 * browser not list it. */
function zones(current: string): string[] {
  const all = Intl.supportedValuesOf('timeZone');
  return all.includes(current) ? all : [current, ...all];
}

const draftOf = (s: WorkspaceSettings) => ({
  name: s.name,
  defaultLanguage: s.defaultLanguage,
  timeZone: s.timeZone,
});

const changeOf = (d: ReturnType<typeof draftOf>): WorkspaceChange => d;

/** The workspace's name, logo, default language and time zone. */
export function WorkspaceForm({ settings }: { settings: WorkspaceSettings }) {
  const { t } = useTranslation();
  const { draft, set, section } = useWorkspaceDraft(settings, draftOf, changeOf);
  const logo = useLogoChange(settings);
  return (
    <WorkspaceSettingsSection
      title={t('workspace.general.title')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('workspace.general.name')}>{settings.name}</Fact>
          <Fact label={t('workspace.logo.title')}>
            <LogoFact settings={settings} />
          </Fact>
          <Fact label={t('workspace.general.language')}>
            {t(`workspace.language.${settings.defaultLanguage}`)}
          </Fact>
          <Fact label={t('workspace.general.timeZone')}>{settings.timeZone}</Fact>
        </FactList>
      }
      {...section}
      also={logo}
    >
      <TextField
        id="workspace-name"
        label={t('workspace.general.name')}
        value={draft.name}
        onChange={(event) => {
          set({ name: event.target.value });
        }}
        required
        maxLength={100}
      />
      {logo.field}
      <Select
        id="workspace-language"
        label={t('workspace.general.language')}
        hint={t('workspace.general.languageHint')}
        value={draft.defaultLanguage}
        onChange={(event) => {
          const next = languages.find((l) => l === event.target.value);
          if (next) set({ defaultLanguage: next });
        }}
      >
        {languages.map((l) => (
          <option key={l} value={l}>
            {t(`workspace.language.${l}`)}
          </option>
        ))}
      </Select>
      <Select
        id="workspace-zone"
        label={t('workspace.general.timeZone')}
        hint={t('workspace.general.timeZoneHint')}
        value={draft.timeZone}
        onChange={(event) => {
          set({ timeZone: event.target.value });
        }}
      >
        {zones(settings.timeZone).map((zone) => (
          <option key={zone} value={zone}>
            {zone}
          </option>
        ))}
      </Select>
    </WorkspaceSettingsSection>
  );
}
