// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, DialogFooter } from '@data-insights-ai/ui';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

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
