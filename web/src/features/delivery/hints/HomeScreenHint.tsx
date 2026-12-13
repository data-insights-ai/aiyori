// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter } from '@data-insights-ai/ui';
import { useQuery } from '@tanstack/react-query';
import { Share, SquarePlus } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { Trans, useTranslation } from 'react-i18next';

import { pushNeedsHomeScreen } from '../../../app/platform';
import { AppBanner, useBanner } from './AppBanner';
import { deliveryOptions } from '../delivery';
import './hints.css';

/** A name of Safari's as the steps show it: its icon beside its word. */
function SafariLabel({ icon, children }: { icon: ReactNode; children?: ReactNode }) {
  return (
    <strong className="home-screen-label">
      {icon}
      {children}
    </strong>
  );
}

/**
 * The three steps, each with what the person will see: Safari's toolbar
 * with its Share button, the share sheet's "Add to Home Screen", Aiyori's
 * icon on the Home Screen. The pictures are decoration; the text says it
 * all.
 */
export function HomeScreenSteps() {
  const { t } = useTranslation();
  const share = <Share aria-hidden size={16} />;
  const add = <SquarePlus aria-hidden size={16} />;
  return (
    <ol className="home-screen-steps">
      <li>
        <span className="home-screen-picture" aria-hidden>
          <span className="home-screen-toolbar">
            <span />
            <span className="is-marked">{share}</span>
            <span />
          </span>
        </span>
        <span>
          <Trans
            i18nKey="notify.homeScreen.share"
            components={{ share: <SafariLabel icon={share} /> }}
          />
        </span>
      </li>
      <li>
        <span className="home-screen-picture" aria-hidden>
          <span className="home-screen-row">
            {t('notify.homeScreen.addItem')}
            {add}
          </span>
        </span>
        <span>
          <Trans i18nKey="notify.homeScreen.add" components={{ add: <SafariLabel icon={add} /> }} />
        </span>
      </li>
      <li>
        <span className="home-screen-picture" aria-hidden>
          <img src="/icons/apple-touch-icon.png" alt="" />
        </span>
        <span>{t('notify.homeScreen.open')}</span>
      </li>
    </ol>
  );
}

/** The steps in a sheet from the bottom, from the banner's "Show me how". */
function HomeScreenSheet({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  return (
    <Dialog
      open
      placement="bottom"
      size="sm"
      title={t('notify.homeScreen.sheetTitle')}
      closeLabel={t('notify.homeScreen.done')}
      onClose={onClose}
    >
      <HomeScreenSteps />
      <DialogFooter>
        <Button onClick={onClose}>{t('notify.homeScreen.done')}</Button>
      </DialogFooter>
    </Dialog>
  );
}

/** The banner at the top of the start screen, in Safari on iPhone and
 * iPad while Aiyori is not on the Home Screen and the server sends push,
 * until it is put away on this device; "Show me how" opens the steps. */
export function HomeScreenNotice() {
  const { t } = useTranslation();
  const banner = useBanner('homeScreen', pushNeedsHomeScreen);
  const options = useQuery({ ...deliveryOptions, enabled: !banner.hidden });
  const [showing, setShowing] = useState(false);
  if (banner.hidden || options.data?.push !== true) return null;
  return (
    <>
      <AppBanner
        banner={banner}
        title={t('notify.homeScreen.title')}
        body={t('notify.homeScreen.body')}
        action={
          <Button
            size="sm"
            aria-haspopup="dialog"
            onClick={() => {
              setShowing(true);
            }}
          >
            {t('notify.homeScreen.how')}
          </Button>
        }
      />
      {showing && (
        <HomeScreenSheet
          onClose={() => {
            setShowing(false);
          }}
        />
      )}
    </>
  );
}
