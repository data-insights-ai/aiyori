// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, PageHeader, PageHeaderAside, PageHeaderTitle } from '@data-insights-ai/ui';
import { ArrowLeft } from 'lucide-react';
import {
  cloneElement,
  createContext,
  type MouseEvent,
  type ReactElement,
  type ReactNode,
  useContext,
  useState,
} from 'react';

import { useUpClick } from '../navigation/backStack';
import { usePhoneLayout } from '../media';

/** A back arrow's link, such as `<Link to="/settings" />`. */
type BackLink = ReactElement<{
  replace?: boolean;
  onClick?: (event: MouseEvent<HTMLAnchorElement>) => void;
}>;

const Slot = createContext<{
  slot: HTMLElement | null;
  setSlot: (el: HTMLElement | null) => void;
} | null>(null);

/** Lets a part of the screen below a TopBar put the screen's one action
 * into the bar (`useTopBarSlot`), as a list card on a phone does. */
export function TopBarSlot({ children }: { children: ReactNode }) {
  const [slot, setSlot] = useState<HTMLElement | null>(null);
  return <Slot value={{ slot, setSlot }}>{children}</Slot>;
}

/** The place for the screen's one action in its TopBar, to portal into;
 * null without a bar or when the bar has an action of its own. */
export function useTopBarSlot(): HTMLElement | null {
  return useContext(Slot)?.slot ?? null;
}

/**
 * A screen's one top bar, as an app's: one back arrow and the screen's
 * name as its h1. A phone's page of sections and a conversation's details
 * use it instead of a big title with text links back. Without an action
 * of its own it holds one that the screen's list card puts there.
 */
export function TopBar({
  title,
  back,
  backLabel,
  action,
}: {
  title: string;
  /** The link the arrow is, such as `<Link to="/settings" />`: it goes
   * back when the entry below is its address, else replaces this entry. */
  back: BackLink;
  /** Where the arrow goes, for assistive technology: "Settings". */
  backLabel: string;
  /** The screen's one action at the bar's end, such as a filter. */
  action?: ReactNode;
}) {
  const slot = useContext(Slot);
  const up = useUpClick();
  return (
    <header className="topbar">
      <Button
        variant="ghost"
        iconOnly
        aria-label={backLabel}
        title={backLabel}
        render={cloneElement(back, { replace: true, onClick: up })}
      >
        <ArrowLeft aria-hidden />
      </Button>
      <h1>{title}</h1>
      {action === undefined ? (
        <span className="topbar-action" ref={slot?.setSlot} />
      ) : (
        <span className="topbar-action">{action}</span>
      )}
    </header>
  );
}

/**
 * The head of a page that the phone's Chats screen lists (Threads, Saved,
 * Drafts, Scheduled, Reminders): at a desk its title, lede and actions; on
 * a phone a TopBar back to that screen, the actions at its end and the
 * lede left out, as the screen it came from says what the page is.
 */
export function ListPageHeader({
  title,
  lede,
  actions,
  back,
  backLabel,
}: {
  title: string;
  lede: string;
  actions?: ReactNode;
  back: BackLink;
  backLabel: string;
}) {
  const phone = usePhoneLayout();
  if (phone) return <TopBar title={title} back={back} backLabel={backLabel} action={actions} />;
  return (
    <PageHeader lede={lede}>
      <PageHeaderTitle>{title}</PageHeaderTitle>
      {actions !== undefined && <PageHeaderAside>{actions}</PageHeaderAside>}
    </PageHeader>
  );
}
