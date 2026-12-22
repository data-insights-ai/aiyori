// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  ChoiceGroup,
  Page,
  PageHeader,
  PageHeaderTitle,
  Pressable,
  themeChoices,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import {
  ChevronRight,
  CircleQuestionMark,
  ExternalLink,
  LogOut,
  Settings,
  ShieldCheck,
  SunMoon,
} from 'lucide-react';
import { cloneElement, type ReactElement, type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { MyStatusDialog, useMyStatusLabel } from '../../features/chat/presence';
import { useMe, useSignOut } from '../../features/identity';
import { ErrorText } from '../../ui/ErrorText';
import { useThemeChoice } from '../../features/people/preferences';
import { Avatar } from '../../features/people/profile';
import { administers } from '../shell/administers';
import { AppVersion } from '../release/AppVersion';
import { usePageTitle } from '../pageTitle';
import { docsStart } from '../help';

/**
 * The person's own page, the phone's "You" tab, as an app's grouped list:
 * their avatar and name with their status as a row to change it, then
 * the settings, the administration for those who have it and the
 * documentation, the theme, signing out, and the running release at the
 * bottom; what the sidebar's account menu and footer hold at a desk.
 */
export function YouPage() {
  const { t } = useTranslation();
  const me = useMe().data;
  const status = useMyStatusLabel(me?.id ?? '');
  const signOut = useSignOut();
  const [editing, setEditing] = useState(false);
  usePageTitle(t('navigation.you'));
  if (!me) return null;
  return (
    <Page width="list">
      <PageHeader>
        <PageHeaderTitle>{t('navigation.you')}</PageHeaderTitle>
      </PageHeader>
      <ul className="item-list you-list" aria-label={t('navigation.profile')}>
        <li className="item-row you-profile">
          <span className="item-row-icon">
            <Avatar name={me.displayName} userId={me.id} size={64} />
          </span>
          <span className="item-row-main">
            <span className="item-row-title">{me.displayName}</span>
            <Pressable
              layout="block"
              className="you-status"
              onClick={() => {
                setEditing(true);
              }}
            >
              {status}
            </Pressable>
          </span>
        </li>
      </ul>
      <ul className="item-list you-list" aria-label={t('navigation.label')}>
        <Row icon={<Settings />} label={t('navigation.settings')} link={<Link to="/settings" />} />
        {administers(me.role) && (
          <Row icon={<ShieldCheck />} label={t('navigation.admin')} link={<Link to="/admin" />} />
        )}
        <Row
          icon={<CircleQuestionMark />}
          label={t('navigation.help')}
          // The documentation opens in a new tab; the row says so.
          note={t('navigation.newTab')}
          end={<ExternalLink />}
          link={<a href={docsStart} target="_blank" rel="noopener" />}
        />
      </ul>
      <ThemeRow />
      <SignOutRows guest={me.role === 'guest'} signOut={signOut} />
      <AppVersion className="app-version you-version" measures reloadButton />
      {editing && (
        <MyStatusDialog
          me={me.id}
          onClose={() => {
            setEditing(false);
          }}
        />
      )}
    </Page>
  );
}

/** A row that opens a place: its icon, its name, and a mark at its end. */
function Row({
  icon,
  label,
  link,
  note,
  end = <ChevronRight />,
}: {
  icon: ReactNode;
  label: string;
  link: ReactElement<{ className?: string }>;
  /** Said to assistive technology after the name, such as "opens in a new tab". */
  note?: string;
  end?: ReactNode;
}) {
  return (
    <li className="item-row">
      <span className="item-row-icon" aria-hidden>
        {icon}
      </span>
      {cloneElement(
        link,
        { className: 'item-row-main' },
        <span className="item-row-title">
          {label}
          {note && <span className="visually-hidden"> ({note})</span>}
        </span>,
      )}
      <span className="item-row-icon" aria-hidden>
        {end}
      </span>
    </li>
  );
}

/** The theme as segments, which the account menu chooses at a desk. */
function ThemeRow() {
  const theme = useThemeChoice();
  return (
    <div className="item-list you-list">
      <div className="item-row you-theme-row">
        <span className="item-row-icon" aria-hidden>
          <SunMoon />
        </span>
        {/* The row names it as the others do; the legend says it to assistive technology. */}
        <span className="item-row-title you-theme-label" aria-hidden>
          {theme.labels.theme}
        </span>
        <ChoiceGroup
          className="you-theme"
          hideLegend
          name="you-theme"
          legend={theme.labels.theme}
          appearance="segments"
          value={theme.value}
          onChange={(v) => {
            theme.choose(v as (typeof themeChoices)[number]);
          }}
          options={themeChoices.map((choice) => ({ value: choice, label: theme.labels[choice] }))}
        />
      </div>
      <ErrorText error={theme.error} />
    </div>
  );
}

/** Signing out, and for anyone but a guest, whose sign-out always forgets
 * the device, signing out and forgetting it. */
function SignOutRows({
  guest,
  signOut,
}: {
  guest: boolean;
  signOut: ReturnType<typeof useSignOut>;
}) {
  const { t } = useTranslation();
  const row = (label: string, forgetDevice: boolean) => (
    <li className="item-row">
      <Pressable
        layout="block"
        className="item-row-main you-sign-out"
        onClick={() => {
          signOut.mutate({ forgetDevice });
        }}
      >
        <span className="item-row-icon" aria-hidden>
          <LogOut />
        </span>
        <span className="item-row-title">{label}</span>
      </Pressable>
    </li>
  );
  return (
    <ul className="item-list you-list" aria-label={t('navigation.signOut')}>
      {row(t('navigation.signOut'), false)}
      {!guest && row(t('navigation.signOutForget'), true)}
    </ul>
  );
}
