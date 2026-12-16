// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Flyout, FlyoutFooter, FlyoutTrigger, TextLink } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Bell } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ActivityList, MarkAllDone, useActivityItems } from './ActivityList';
import { badged } from './inboxItems';
import './inbox.css';

/** The bell in the desk's bar: Activity in a panel. Its badge counts the
 * items Activity lists but reactions (badged), its panel lists them as the page's All filter
 * does, each opening its place or marked done, and "Mark all done" does
 * them all; one query feeds the three, so they never differ. */
export function NotificationBell({ me }: { me: string }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const activity = useActivityItems(me);
  const close = () => {
    setOpen(false);
  };
  return (
    <Flyout id="activity" title={t('inbox.title')} open={open} onOpenChange={setOpen}>
      <FlyoutTrigger>
        <Button
          variant="ghost"
          iconOnly
          aria-label={t('inbox.title')}
          badge={activity.items.filter(badged).length}
          badgeUnit={t('notify.bell.toDo')}
          aria-expanded={open}
          aria-controls="activity"
          onClick={() => {
            setOpen(!open);
          }}
        >
          <Bell aria-hidden />
        </Button>
      </FlyoutTrigger>
      <div className="bell-activity">
        <ActivityList activity={activity} items={activity.items} onOpen={close} />
      </div>
      <FlyoutFooter>
        <TextLink render={<Link to="/settings/notifications" onClick={close} />}>
          {t('notify.bell.settings')}
        </TextLink>
        {activity.items.length > 0 && (
          <MarkAllDone activity={activity} items={activity.items} variant="ghost" />
        )}
      </FlyoutFooter>
    </Flyout>
  );
}
