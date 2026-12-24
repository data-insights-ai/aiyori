// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Panel,
  PanelActions,
  PanelLead,
  Pressable,
  RecordCard,
} from '@data-insights-ai/ui';
import { Plus } from 'lucide-react';
import {
  createContext,
  type ReactNode,
  type RefObject,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { createPortal } from 'react-dom';

import { ListFilters } from './ListFilters';
import { type Empty, ListStates } from './listStates';
import { usePhoneLayout } from '../media';
import { useTopBarSlot } from '../page/TopBar';

/** The name of the section or part around a collection, whose heading
 * (`.section-title`) steps back when the collection has the same title:
 * the card's head then names it once, beside its action. */
export const SectionName = createContext<string | undefined>(undefined);

/**
 * A collection on its card, the one way a list of records shows: the
 * card's head holds its title and its one "New …" action on one line,
 * then what it holds as a lede, its filters, then what went wrong, a
 * loading line or the empty state (`ListStates`), always inside the
 * card, else the rows. A page or part that is this one card shows its
 * title once (`.section-title`); on a phone it draws no surface, the list
 * runs edge to edge, and its action is the icon at the lede's end
 * (`.collection` in styles.css), or without a lede the top bar's one
 * action (`useTopBarSlot`). Several on one page keep their cards
 * and their labelled actions.
 */
export function Collection({
  title,
  heading = 3,
  note,
  newLabel,
  onNew,
  filters,
  search,
  pending = false,
  error,
  empty = false,
  children,
}: {
  title: string;
  /** The title's level; none where the section around has this title. */
  heading?: 2 | 3 | 4;
  note?: string;
  newLabel?: string;
  /** Opens the create dialog; without it the card has no create action. */
  onNew?: (() => void) | undefined;
  /** A field that filters the list without a search (which assistant or
   * channel), in a filter bar the title names. */
  filters?: ReactNode;
  /** The list's search with its filters, a ListFilters: on the card as it
   * is, so its bar takes the card's width and folds by it. */
  search?: ReactNode;
  pending?: boolean;
  /** What went wrong (an ErrorText), inside the card. */
  error?: ReactNode;
  /** The empty state, or false while there are rows. */
  empty?: Empty | false;
  /** The rows. */
  children?: ReactNode;
}) {
  const part = useContext(SectionName) === title;
  const level = part ? false : heading;
  const action = useHeadAction(part, note !== undefined, newLabel, onNew);
  return (
    <Panel
      title={title}
      {...(level ? { heading: level } : {})}
      className={part ? 'collection is-part' : 'collection'}
      // On a phone a page that is this one card draws no surface; several
      // on a page each keep theirs, their action beside the title.
      narrow={part ? 'bleed' : 'inline'}
    >
      {/* The panel finds its head's actions by their type: no wrapper. */}
      {action}
      {note !== undefined && <PanelLead>{note}</PanelLead>}
      {filters !== undefined && <ListFilters label={title} field={filters} />}
      {search}
      <ListStates pending={pending} error={error} empty={empty} />
      {children}
    </Panel>
  );
}

/** The card's one create action in its head; on a phone, for the page's
 * one card (`part`) without a lede, in the top bar instead of on a line
 * of its own. */
function useHeadAction(
  part: boolean,
  lede: boolean,
  label: string | undefined,
  onNew: (() => void) | undefined,
) {
  const bar = useTopBarSlot();
  const into = usePhoneLayout() && part && !lede ? bar : null;
  const { button, opens } = useFocusOnMovedAction(into);
  if (label === undefined || !onNew) return null;
  const action = (
    <NewAction
      ref={button}
      label={label}
      onNew={() => {
        opens();
        onNew();
      }}
      named={!part || !lede}
    />
  );
  return into ? createPortal(action, into) : <PanelActions>{action}</PanelActions>;
}

const openDialog = () => document.querySelector('dialog[open]');

/** A phone turned while the create dialog is open moves the action that
 * opened it between the card and the top bar, as another button: closed,
 * the dialog finds the old one gone, and the new one takes the focus. */
function useFocusOnMovedAction(into: HTMLElement | null) {
  const button = useRef<HTMLButtonElement>(null);
  const opened = useRef(false);
  const place = useRef(into);
  useEffect(() => {
    if (place.current === into) return;
    place.current = into;
    if (!opened.current || !openDialog()) return;
    const observer = new MutationObserver(() => {
      if (openDialog()) return;
      observer.disconnect();
      opened.current = false;
      // After the dialog gave the focus back to what opened it, if it could.
      setTimeout(() => {
        if (focusLost()) button.current?.focus({ preventScroll: true });
      });
    });
    observer.observe(document.body, { childList: true, subtree: true });
    return () => {
      observer.disconnect();
    };
  }, [into]);
  const opens = () => {
    opened.current = true;
  };
  return { button, opens };
}

/** The card's one create action. On a phone its icon alone where it
 * stands beside a page's lede that says what it adds; `named`, on a card
 * among others or with nothing beside it, its label shows. */
function NewAction({
  ref,
  label,
  onNew,
  named,
}: {
  ref: RefObject<HTMLButtonElement | null>;
  label: string;
  onNew: () => void;
  named: boolean;
}) {
  const phone = usePhoneLayout() && !named;
  return (
    <Button
      ref={ref}
      variant="primary"
      size="sm"
      wrap
      iconOnly={phone}
      {...(phone ? { 'aria-label': label, title: label } : {})}
      onClick={onNew}
      data-collection-new=""
    >
      <Plus aria-hidden />
      {!phone && label}
    </Button>
  );
}

/**
 * Where the focus goes when a row leaves while it, or the dialog it
 * opened, held the focus (its record was deleted, WCAG 2.4.3): the
 * collection's "New …" action, else the heading of the section around it.
 */
function fallbackFor(row: HTMLElement) {
  for (let at = row.parentElement; at; at = at.parentElement) {
    const create = at.querySelector<HTMLElement>('[data-collection-new]');
    if (create) return create;
  }
  // A section page and a channel details tab are regions named by aria-label.
  const heading = row.closest('section[aria-label]')?.querySelector<HTMLElement>('h2');
  if (heading) heading.tabIndex = -1;
  return heading ?? null;
}

const focusLost = () => document.activeElement === null || document.activeElement === document.body;

const inDialog = (el: unknown) =>
  el instanceof Element && el.closest('[role=dialog], [role=alertdialog], dialog') !== null;

/** Whether the focus is on the row's button, or in the dialog it opened
 * or lost with that dialog, which leaves in the same change. */
function holdsFocus(button: HTMLElement, opened: boolean): boolean {
  const at = document.activeElement;
  if (at === button) return true;
  return opened && (at === null || at === document.body || inDialog(at));
}

/**
 * One record in a collection, a row whose name opens it in a side dialog:
 * the whole row is the target, a chevron at its end. Its details,
 * actions and edit form live in the dialog, never in the row. A row that
 * leaves while the focus was on it or in its dialog hands it on
 * (`fallbackFor`); one removed while the person is elsewhere does not.
 */
export function RecordRow({
  title,
  onOpen,
  children,
}: {
  title: string;
  onOpen: () => void;
  /** The row's mark, detail line and status (`RecordMark`, `RecordDetail`, `RecordStatus`). */
  children?: ReactNode;
}) {
  const ref = useRef<HTMLButtonElement>(null);
  // Whether this row's dialog is open: set by opening it, cleared when its
  // close hands the focus back to the row or the person moves elsewhere.
  const opened = useRef(false);
  useLayoutEffect(() => {
    const button = ref.current;
    return () => {
      // Only a row the person was on hands the focus on; one a refetch or
      // a realtime change removes leaves it where it is.
      if (!button || !holdsFocus(button, opened.current)) return;
      const target = fallbackFor(button);
      if (!target) return;
      // After the row and any dialog it opened are gone: the dialog hands
      // the focus back to the row, which is no longer there.
      setTimeout(() => {
        if (focusLost() && target.isConnected) target.focus();
      });
    };
  }, []);
  return (
    <RecordCard
      layout="row"
      title={title}
      heading={3}
      render={
        <Pressable
          layout="block"
          ref={ref}
          onFocus={() => {
            opened.current = false;
          }}
          onBlur={(event) => {
            const to = event.relatedTarget;
            if (to !== null && !inDialog(to)) opened.current = false;
          }}
          onClick={() => {
            opened.current = true;
            onOpen();
          }}
        />
      }
    >
      {children}
    </RecordCard>
  );
}

/** Which record of a collection is open in its dialog, or that the create
 * dialog is: `null` while none is. It starts with the one the address
 * names, if any. */
export function useOpened<T>(first?: T) {
  const [opened, setOpened] = useState<T | null>(first ?? null);
  return {
    opened,
    open: (value: T) => {
      setOpened(value);
    },
    close: () => {
      setOpened(null);
    },
  };
}

/** Whether a collection's create dialog is open. */
export function useCreating() {
  const [opened, setOpened] = useState(false);
  return {
    opened,
    start: () => {
      setOpened(true);
    },
    close: () => {
      setOpened(false);
    },
  };
}
