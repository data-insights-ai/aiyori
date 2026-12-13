// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, DialogFooter } from '@data-insights-ai/ui';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ToolButton, useToolDone } from '../../ui/composerTools';

import './drive/drive.css';

/** A picker's results (Drive files, mails): how many it found while it
 * searches, each a full-width button, and Cancel. */
export function PickList<T extends { id: string }>({
  items,
  status,
  icon,
  label,
  onPick,
  onClose,
}: {
  items: readonly T[];
  status: string;
  icon: ReactNode;
  label: (item: T) => string;
  onPick: (item: T) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <p role="status" className="drive-card-meta">
        {status}
      </p>
      <ul className="drive-files">
        {items.map((item) => (
          <li key={item.id}>
            <Button
              type="button"
              variant="ghost"
              title={label(item)}
              onClick={() => {
                onPick(item);
              }}
            >
              {icon}
              <span>{label(item)}</span>
            </Button>
          </li>
        ))}
      </ul>
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t('google.drive.cancel')}
        </Button>
      </DialogFooter>
    </>
  );
}

/** A tool in the composer's "+" that opens a picker (Drive files, mails).
 * What the picker hands on goes into the text, and the "+" closes, so the
 * composer shows on a phone; it rendered inside the "+", where its sheet
 * is (useToolDone). */
export function PickerTool({
  label,
  icon,
  picker,
}: {
  label: string;
  icon: ReactNode;
  /** The open picker: closed without a pick, or done after one. */
  picker: (p: { onClose: () => void; onDone: () => void }) => ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const done = useToolDone();
  return (
    <>
      <ToolButton
        label={label}
        icon={icon}
        onClick={() => {
          setOpen(true);
        }}
      />
      {open &&
        picker({
          onClose: () => {
            setOpen(false);
          },
          onDone: () => {
            setOpen(false);
            done();
          },
        })}
    </>
  );
}
