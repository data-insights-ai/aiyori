// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Menu,
  MenuDivider,
  MenuGroup,
  MenuItem,
  SidebarMenuButton,
  SidebarMenuItem,
  themeChoices,
} from '@data-insights-ai/ui';
import {
  type ComponentProps,
  type ReactNode,
  type RefObject,
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
} from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../api/schema.gen';
import { MyStatusDialog, useMyStatusLabel } from '../../features/chat/presence';
import { useSignOut } from '../../features/identity';
import { ErrorText } from '../../ui/ErrorText';
import { useNotificationSettings } from '../../features/notify';
import { useThemeChoice } from '../../features/people/preferences';
import { Avatar } from '../../features/people/profile';
import { usePersonLookup } from '../../features/people/directory';

type User = components['schemas']['User'];

/** The person's own entry at the foot of the sidebar: their avatar and
 * name, opening the design system's menu with their status, the theme and
 * signing out. The dialog and a refused theme show beside the menu, which
 * has closed by then; closing the dialog returns to the name
 * (useBackToName). */
export function AccountMenu({ me }: { me: User }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState(false);
  const nameRef = useRef<HTMLButtonElement | null>(null);
  const what = useId();
  const status = useMyStatusLabel(me.id);
  const theme = useThemeChoice();
  const signOut = useSignOut();
  useBackToName(editing, nameRef);
  const version = usePersonLookup()(me.id)?.avatarVersion;
  // Appearing offline shows here, where one looks at oneself.
  const hidden = useNotificationSettings().data?.appearOffline === true;
  const avatar = <Avatar name={me.displayName} userId={me.id} version={version} size={16} />;
  return (
    <SidebarMenuItem>
      <>
        <Menu
          open={open}
          onOpenChange={setOpen}
          label={t('navigation.account')}
          align="start"
          trigger={(props) => (
            <NameButton
              label={me.displayName}
              described={what}
              menu={props}
              nameRef={nameRef}
              {...(hidden ? { badge: t('navigation.offline') } : {})}
            >
              {avatar}
            </NameButton>
          )}
        >
          <MenuItem
            onSelect={() => {
              setOpen(false);
              setEditing(true);
            }}
          >
            {status}
          </MenuItem>
          <MenuDivider />
          <ThemeGroup
            theme={theme}
            onChosen={() => {
              setOpen(false);
            }}
          />
          <MenuDivider />
          <SignOutItems
            guest={me.role === 'guest'}
            signOut={signOut}
            close={() => {
              setOpen(false);
            }}
          />
        </Menu>
        <span hidden id={what}>
          {hidden
            ? `${t('navigation.account')}, ${t('navigation.appearsOffline')}`
            : t('navigation.account')}
        </span>
        <ErrorText error={theme.error} />
        {editing && (
          <MyStatusDialog
            me={me.id}
            onClose={() => {
              setEditing(false);
            }}
          />
        )}
      </>
    </SidebarMenuItem>
  );
}

/** The name that opens the menu, named by its visible text (label in
 * name) and described by what it opens. It holds the menu's ref and ours,
 * merged once; the design system's type names no ref, hence the spread. */
function NameButton({
  label,
  described,
  menu,
  nameRef,
  badge,
  children,
}: {
  label: string;
  described: string;
  menu: MenuTriggerProps;
  nameRef: RefObject<HTMLButtonElement | null>;
  /** "Offline" while one appears offline. */
  badge?: string;
  children: ReactNode;
}) {
  const { ref: menuRef, ...wiring } = menu;
  const ref = useCallback(
    (node: HTMLButtonElement | null) => {
      menuRef(node);
      nameRef.current = node;
    },
    [menuRef, nameRef],
  );
  return (
    <SidebarMenuButton
      label={label}
      aria-describedby={described}
      menu
      {...(badge === undefined ? {} : { badge, badgeTone: 'neutral' as const })}
      {...{ ...wiring, ref }}
    >
      {children}
    </SidebarMenuButton>
  );
}

type MenuTriggerProps = Parameters<ComponentProps<typeof Menu>['trigger']>[0];

/** Puts the focus back on the name once the status dialog has gone. The
 * item that opened it is gone too, and closing a dialog sends the focus to
 * the body, or on a phone into the drawer, after its onClose; so this waits
 * for the dialog to unmount. */
function useBackToName(editing: boolean, nameRef: RefObject<HTMLButtonElement | null>) {
  const was = useRef(false);
  useEffect(() => {
    if (editing) was.current = true;
    else if (was.current) {
      was.current = false;
      nameRef.current?.focus();
    }
  }, [editing, nameRef]);
}

/** The theme as a labelled group of choices in the menu. */
function ThemeGroup({
  theme,
  onChosen,
}: {
  theme: ReturnType<typeof useThemeChoice>;
  onChosen: () => void;
}) {
  return (
    <MenuGroup label={theme.labels.theme}>
      {themeChoices.map((choice) => (
        <MenuItem
          key={choice}
          checked={choice === theme.value}
          onSelect={() => {
            onChosen();
            theme.choose(choice);
          }}
        >
          {theme.labels[choice]}
        </MenuItem>
      ))}
    </MenuGroup>
  );
}

/** Signing out, and for anyone but a guest, whose sign-out always forgets
 * the device, signing out and forgetting it. */
function SignOutItems({
  guest,
  signOut,
  close,
}: {
  guest: boolean;
  signOut: ReturnType<typeof useSignOut>;
  close: () => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <MenuItem
        onSelect={() => {
          close();
          signOut.mutate({});
        }}
      >
        {t('navigation.signOut')}
      </MenuItem>
      {!guest && (
        <MenuItem
          onSelect={() => {
            close();
            signOut.mutate({ forgetDevice: true });
          }}
        >
          {t('navigation.signOutForget')}
        </MenuItem>
      )}
    </>
  );
}
