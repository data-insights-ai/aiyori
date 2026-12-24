// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Panel, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Workflow } from '../queries';
import { UpkeepDialog } from './UpkeepDialog';

/**
 * A channel's upkeep below its workflows: what it does, and for the
 * channel's managers the dialog that switches it on or changes it. Once
 * on, it is a workflow of the list like any other, with its runs.
 */
export function ChannelUpkeep({
  channelId,
  workflows,
}: {
  channelId: string;
  workflows: readonly Workflow[];
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const upkeep = workflows.find((w) => w.builtIn === 'upkeep');
  return (
    <Panel title={t('workflows.upkeep.name')} heading={3}>
      <Stack gap={12}>
        <p>{t('workflows.upkeep.what')}</p>
        <div>
          <Button
            variant="secondary"
            onClick={() => {
              setOpen(true);
            }}
          >
            {t(upkeep ? 'workflows.upkeep.change' : 'workflows.upkeep.turnOn')}
          </Button>
        </div>
      </Stack>
      {open && (
        <UpkeepDialog
          channelId={channelId}
          upkeep={upkeep}
          onClose={() => {
            setOpen(false);
          }}
        />
      )}
    </Panel>
  );
}
