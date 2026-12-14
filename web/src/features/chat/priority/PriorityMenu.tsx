// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Menu,
  MenuCheckboxItem,
  MenuDivider,
  MenuGroup,
  MenuItem,
} from '@data-insights-ai/ui';
import { CircleExclamationPoint, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { MessagePriority } from './priority';
import { ToolButton, useToolDone } from '../../../ui/composerTools';
import '../chat.css';

const levels: MessagePriority['level'][] = ['standard', 'important', 'urgent'];

/** The composer's "Priority…" in its "+", as Mattermost's: a level, and
 * whether to ask the readers to acknowledge; for a new message only, not
 * a reply. A choice closes the "+". */
export function PriorityMenu({
  value,
  onChange,
}: {
  value: MessagePriority | undefined;
  onChange: (priority: MessagePriority | undefined) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const done = useToolDone();
  const level = value?.level ?? 'standard';
  const requestAck = value?.requestAck ?? false;
  const change = (next: MessagePriority) => {
    onChange(next.level === 'standard' && !next.requestAck ? undefined : next);
  };
  // A level closes the menu; asking for acknowledgements is on or off, and
  // the menu stays open to show it take.
  const set = (next: MessagePriority) => {
    setOpen(false);
    change(next);
    done();
  };
  return (
    <Menu
      open={open}
      onOpenChange={setOpen}
      label={t('chat.priority.label')}
      trigger={(props) => (
        <ToolButton
          {...props}
          label={t('chat.priority.add')}
          icon={<CircleExclamationPoint aria-hidden />}
        />
      )}
    >
      <MenuGroup label={t('chat.priority.label')}>
        {levels.map((l) => (
          <MenuItem
            key={l}
            checked={l === level}
            onSelect={() => {
              set({ level: l, requestAck });
            }}
          >
            {t(`chat.priority.${l}`)}
          </MenuItem>
        ))}
      </MenuGroup>
      <MenuDivider />
      <MenuCheckboxItem
        checked={requestAck}
        onCheckedChange={(ask) => {
          change({ level, requestAck: ask });
        }}
      >
        {t('chat.priority.requestAck')}
      </MenuCheckboxItem>
    </Menu>
  );
}

/** A chip above the text: the priority chosen for the message, with a
 * way to drop it. */
export function PriorityChosen({
  value,
  onClear,
}: {
  value: MessagePriority | undefined;
  onClear: () => void;
}) {
  const { t } = useTranslation();
  if (!value) return null;
  const parts = [
    ...(value.level === 'standard' ? [] : [t(`chat.priority.${value.level}`)]),
    ...(value.requestAck ? [t('chat.priority.requestAck')] : []),
  ];
  return (
    <p className={`att-chip composer-chip is-${value.level}`}>
      <CircleExclamationPoint className="att-chip-icon" aria-hidden />
      <span>{parts.join(' · ')}</span>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        iconOnly
        aria-label={t('chat.priority.clear')}
        title={t('chat.priority.clear')}
        onClick={onClear}
      >
        <X aria-hidden />
      </Button>
    </p>
  );
}
