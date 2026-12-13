// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  SidebarMenuButton,
  SidebarMenuItem,
  TextLink,
  useSidebar,
} from '@data-insights-ai/ui';
import { useQuery } from '@tanstack/react-query';
import { RefreshCw } from 'lucide-react';
import { type MouseEvent, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';

import { reloadInto, updateStore } from '../../worker/register';
import { useTapsToMeasure } from '../measurements/measurementsSwitch';
import { healthQuery, loadedRelease, outdated } from './release';

/**
 * The running release, quiet and selectable, so the people who test can
 * quote it in their feedback: the server's, and this page's as well when
 * it runs another one (ServerRelease). After "Later" in the update dialog
 * this still offers the reload:
 * a quiet link at the sidebar's foot, a button in the You tab, where a
 * thumb has to hit it. Without an answer from the server it shows this page's. In
 * the You tab five taps on it turn the screen measurements on or off
 * (`measures`, ScreenMeasurements).
 */
export function AppVersion({
  className,
  measures = false,
  reloadButton = false,
}: {
  className: string;
  measures?: boolean;
  /** Offers a waiting version as a button rather than a quiet link. */
  reloadButton?: boolean;
}) {
  const { t } = useTranslation();
  const tap = useTapsToMeasure();
  const health = useQuery(healthQuery);
  const update = useSyncExternalStore(updateStore.subscribe, updateStore.get);
  const loaded = loadedRelease();
  const behind = health.data !== undefined && outdated(health.data, loaded);
  const version = health.data ?? (health.isError ? loaded : undefined);
  if (version === undefined && !update) return null;
  const reload = (event: MouseEvent) => {
    // Not a tap that counts towards the measurements.
    event.stopPropagation();
    if (update) reloadInto(update);
  };
  return (
    <p className={className} onClick={measures ? tap : undefined}>
      {version !== undefined && <span>{t('app.version', { version })}</span>}
      {behind && <span>{t('app.versionLoaded', { version: loaded })}</span>}
      {update &&
        (reloadButton ? (
          <Button variant="secondary" onClick={reload}>
            {t('app.update.reload')}
          </Button>
        ) : (
          <TextLink quiet onClick={reload}>
            {t('app.update.reload')}
          </TextLink>
        ))}
    </p>
  );
}

/** The way to a waiting version while the sidebar is the rail, which has
 * no room for AppVersion and its link: after "Later" in the update dialog
 * nothing else leads there. */
export function UpdateRailItem() {
  const { t } = useTranslation();
  const { expanded } = useSidebar();
  const update = useSyncExternalStore(updateStore.subscribe, updateStore.get);
  if (expanded || !update) return null;
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        label={t('app.update.reload')}
        onClick={() => {
          reloadInto(update);
        }}
      >
        <RefreshCw />
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}
