// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { type ReactNode, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { type Dismissal, dismissHint, type Hint, hintDismissed } from './hintDismissal';
import './hints.css';

/** A banner's state: hidden from the start (`shown` false, or put away on
 * this device) or once put away. `away` puts it away, `how` for good or
 * 14 days, and moves the focus to the page's main, taken by `page()` at
 * the tap: the banner may be gone by the time an action ends. */
export function useBanner(hint: Hint, shown: () => boolean) {
  const [hidden, setHidden] = useState(() => !shown() || hintDismissed(hint));
  const ref = useRef<HTMLElement>(null);
  const page = () => ref.current?.closest('main');
  const away = (main: HTMLElement | null | undefined, how?: Dismissal) => {
    if (how) dismissHint(hint, how);
    main?.focus();
    setHidden(true);
  };
  return { hidden, page, away, anchor: ref };
}

export type Banner = ReturnType<typeof useBanner>;

/**
 * The one banner that offers the app to the person: the app's icon, what
 * it is about and one sentence why, its action, "Not now" and "Don't show
 * again". It takes its own line in the page, above the conversations on a
 * phone, so it covers nothing: the Home Screen hint and the push prompt
 * are both this banner.
 */
export function AppBanner({
  banner: { anchor, ...banner },
  title,
  body,
  action,
  error,
}: {
  banner: Banner;
  title: string;
  body: string;
  action: ReactNode;
  error?: ReactNode;
}) {
  const { t } = useTranslation();
  return (
    <section ref={anchor} className="app-banner" aria-label={title}>
      <img className="app-banner-icon" src="/icons/apple-touch-icon.png" alt="" />
      <div className="app-banner-text">
        <p className="app-banner-title">{title}</p>
        <p className="app-banner-body">{body}</p>
        {error}
      </div>
      <div className="app-banner-actions">
        {action}
        <Button
          variant="ghost"
          size="sm"
          onClick={() => {
            banner.away(banner.page(), 'later');
          }}
        >
          {t('notify.homeScreen.later')}
        </Button>
        <Button
          variant="ghost"
          size="sm"
          onClick={() => {
            banner.away(banner.page(), 'never');
          }}
        >
          {t('notify.homeScreen.never')}
        </Button>
      </div>
    </section>
  );
}
