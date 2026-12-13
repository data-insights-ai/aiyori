// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { ErrorText } from '../../../ui/ErrorText';
import { useSlashCommands, NewCommandDialog, SlashCommandDialog } from '../commands';

// The administration's integration section; the API refuses each to
// anyone but admins.

/** /admin/commands: the workspace's slash commands. */
export function SlashCommandsAdminPage() {
  const { t } = useTranslation();
  const commands = useSlashCommands();
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = commands.data?.find((c) => c.id === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={commands.error} />}
        title={t('integrations.command.title')}
        note={t('integrations.command.intro')}
        newLabel={t('integrations.command.new')}
        onNew={creating.start}
        pending={commands.isPending}
        empty={
          commands.data?.length === 0 && {
            title: t('integrations.command.none'),
            body: t('integrations.command.noneBody'),
          }
        }
      >
        {commands.data?.map((c) => (
          <RecordRow
            key={c.id}
            title={`/${c.name}`}
            onOpen={() => {
              opened.open(c.id);
            }}
          >
            <RecordDetail>
              {[c.description, t(`integrations.command.${c.visibility}`)].join(' · ')}
            </RecordDetail>
          </RecordRow>
        ))}
      </Collection>
      {open && <SlashCommandDialog command={open} onClose={opened.close} />}
      {creating.opened && <NewCommandDialog onClose={creating.close} />}
    </Stack>
  );
}
