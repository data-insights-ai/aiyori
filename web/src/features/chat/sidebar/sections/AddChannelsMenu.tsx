// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Menu, MenuItem } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { Plus } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { CreateChannelDialog, useMayCreateChannel } from '../../channels';

/** The "+" at the channels' heading, as Mattermost's: browse the public
 * channels, or create one where the reader may. */
export function AddChannelsMenu() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const mayCreate = useMayCreateChannel();
  const [open, setOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const label = t('sidebar.addChannels');
  return (
    <>
      <Menu
        open={open}
        onOpenChange={setOpen}
        label={label}
        align="end"
        trigger={(props) => (
          <Button {...props} variant="ghost" size="sm" iconOnly aria-label={label} title={label}>
            <Plus aria-hidden />
          </Button>
        )}
      >
        <MenuItem
          onSelect={() => {
            setOpen(false);
            void navigate({ to: '/channels' });
          }}
        >
          {t('navigation.browse')}
        </MenuItem>
        {mayCreate && (
          <MenuItem
            onSelect={() => {
              setOpen(false);
              setCreating(true);
            }}
          >
            {t('chat.create.title')}
          </MenuItem>
        )}
      </Menu>
      {creating && (
        <CreateChannelDialog
          onClose={() => {
            setCreating(false);
          }}
        />
      )}
    </>
  );
}
