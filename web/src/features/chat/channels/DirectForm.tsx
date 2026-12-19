// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Stack, Toolbar } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SideDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { useOpenDirect } from './conversationMutations';
import { PeoplePicker } from '../../people/picker';

/** Opens the direct conversation with up to seven other people, found by
 * searching the directory; `onOpened` closes what holds the form. */
export function DirectForm({ me, onOpened }: { me: string; onOpened?: () => void }) {
  const { t } = useTranslation();
  const open = useOpenDirect();
  const navigate = useNavigate();
  const [people, setPeople] = useState<string[]>([]);

  return (
    <>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (people.length === 0) return;
          open.mutate(people, {
            onSuccess: (c) => {
              onOpened?.();
              void navigate({ to: '/channels/$channelId', params: { channelId: c.id } });
            },
          });
        }}
      >
        <Stack variant="form">
          <PeoplePicker
            id="direct-people"
            label={t('chat.direct.people')}
            hint={t('chat.direct.hint')}
            values={people}
            onChange={setPeople}
            exclude={[me]}
            direct
          />
          <Toolbar align="end">
            <Button type="submit" loading={open.isPending} disabled={people.length === 0}>
              {t('chat.direct.action')}
            </Button>
          </Toolbar>
        </Stack>
      </form>
      <ErrorText error={open.error} />
    </>
  );
}

/** "New message" from the sidebar: a side panel to pick the people, as
 * Mattermost's and Slack's direct message dialogs. */
export function NewDirectDialog({ me, onClose }: { me: string; onClose: () => void }) {
  const { t } = useTranslation();
  return (
    // No lede: the field's hint says how many may be picked.
    <SideDialog title={t('chat.direct.title')} onClose={onClose}>
      <DirectForm me={me} onOpened={onClose} />
    </SideDialog>
  );
}
