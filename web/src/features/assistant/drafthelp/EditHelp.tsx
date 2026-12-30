// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, MenuItem } from '@data-insights-ai/ui';
import { Sparkles } from 'lucide-react';
import type { ComponentProps } from 'react';
import { useTranslation } from 'react-i18next';

import type { MessageMenuPart, WritingHelpPart } from '../../slots';
import { useHelpers } from './helpers';
import { WritingHelp } from './WritingHelp';

/** Writing with one's agent while editing a message: the button under the
 * text, and the panel in its place. */
export function EditHelp({
  channelId,
  threadRootId,
  text,
  ...help
}: ComponentProps<WritingHelpPart>) {
  const { t } = useTranslation();
  const { helpers, off } = useHelpers(channelId);
  if (off || helpers.length === 0) return null;
  return (
    <div>
      {!help.open && (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={() => {
            help.onOpenChange(true);
          }}
        >
          <Sparkles aria-hidden />
          {t('agents.draftHelp.button')}
        </Button>
      )}
      <WritingHelp {...help} at={{ channelId, threadRootId, text }} helpers={helpers} />
    </div>
  );
}

/** "Edit with agent…" in the menu of a message the person may edit. */
export function EditWithAgentItem({
  message,
  close,
  editWithHelp,
}: ComponentProps<MessageMenuPart['Part']>) {
  const { t } = useTranslation();
  const { helpers, off } = useHelpers(message.channelId);
  if (!editWithHelp || off || helpers.length === 0) return null;
  return (
    <MenuItem
      onSelect={() => {
        close();
        editWithHelp();
      }}
    >
      {t('agents.draftHelp.edit')}
    </MenuItem>
  );
}
