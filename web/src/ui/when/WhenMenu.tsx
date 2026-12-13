// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Menu, MenuDivider, MenuItem } from '@data-insights-ai/ui';
import { type ReactNode, type RefObject, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { WhenDialog } from './WhenDialog';
import { type Preset } from './when';

type Trigger = Parameters<typeof Menu>[0]['trigger'];

/**
 * A menu of times: the presets, then "Choose a time…", which opens a
 * dialog with a day and a time. `presets` is called when the menu opens,
 * so "in 20 minutes" counts from then. `disabled` turns them off. `zone` is the person's time
 * zone (people's useTimeZone), which the presets and the dialog use.
 * `open` and `onOpenChange` open it from elsewhere too (a right-click on
 * the composer's Send).
 */
export function WhenMenu({
  label,
  trigger,
  presets,
  zone,
  dialogTitle,
  onPick,
  disabled,
  open: shown,
  onOpenChange,
  anchor,
}: {
  /** The menu's name: "Send later", "Snooze". */
  label: string;
  trigger: Trigger;
  presets: (now: Date, zone: string) => Preset[];
  zone: string;
  dialogTitle: string;
  onPick: (at: Date) => void;
  disabled?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** The control the trigger sits in (the composer's pill): the menu opens against it. */
  anchor?: RefObject<HTMLElement | null>;
}): ReactNode {
  const [own, setOwn] = useState(false);
  const open = shown ?? own;
  const setOpen = onOpenChange ?? setOwn;
  const [opened, setOpened] = useState(open);
  const [now, setNow] = useState(() => new Date());
  // Opened from elsewhere: the presets count from now too.
  if (open !== opened) {
    setOpened(open);
    if (open) setNow(new Date());
  }
  const [choosing, setChoosing] = useState(false);
  const pick = (at: Date) => {
    setOpen(false);
    setChoosing(false);
    onPick(at);
  };
  const times = (
    <WhenItems
      presets={presets(now, zone)}
      disabled={disabled === true}
      onPick={pick}
      onChoose={() => {
        setOpen(false);
        setChoosing(true);
      }}
    />
  );
  return (
    <>
      <Menu
        open={open && !disabled}
        onOpenChange={setOpen}
        label={label}
        align="end"
        {...(anchor ? { anchor } : {})}
        trigger={trigger}
      >
        {times}
      </Menu>
      {
        // In a portal: the menu may sit in a form (the composer), and a form
        // inside a form submits the outer one.
        choosing &&
          createPortal(
            <WhenDialog
              title={dialogTitle}
              zone={zone}
              initial={presets(now, zone)[0]?.at ?? now}
              onClose={() => {
                setChoosing(false);
              }}
              onPick={pick}
            />,
            document.body,
          )
      }
    </>
  );
}

/** The presets, then "Choose a time…": a `WhenMenu`'s items, or a group of
 * another menu's (a message's "Remind me"). */
export function WhenItems({
  presets,
  disabled,
  onPick,
  onChoose,
}: {
  presets: Preset[];
  disabled: boolean;
  onPick: (at: Date) => void;
  onChoose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      {presets.map((p) => (
        <MenuItem
          key={p.key}
          disabled={disabled}
          onSelect={() => {
            onPick(p.at);
          }}
        >
          {t(`schedule.when.${p.key}`)}
        </MenuItem>
      ))}
      <MenuDivider />
      <MenuItem disabled={disabled} onSelect={onChoose}>
        {t('schedule.when.custom')}
      </MenuItem>
    </>
  );
}
