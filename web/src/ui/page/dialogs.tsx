// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  DangerAction,
  Dialog,
  DialogFooter,
  Panel,
  Stack,
} from '@data-insights-ai/ui';
import { type ReactNode, type SyntheticEvent, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { useBackCloses } from '../navigation/backCloses';

/**
 * A record opened from its row, or a create or edit form: the design
 * system's side `Dialog`, which docks in the page's side column where the
 * page is wide enough and covers it otherwise. Focus moves in and returns
 * to what opened it.
 */
export function SideDialog({
  title,
  eyebrow,
  lede,
  size = 'md',
  onClose,
  children,
}: {
  title: string;
  /** The kind of record, such as "HostedAgent". */
  eyebrow?: string | undefined;
  lede?: string | undefined;
  /** `lg` for a record that holds tables of its own. */
  size?: 'md' | 'lg';
  onClose: () => void;
  children: ReactNode;
}) {
  return <Dialog {...useSideHead({ title, eyebrow, lede, size, onClose })}>{children}</Dialog>;
}

/** What a side dialog of either kind passes its `Dialog`: open, at the
 * side, its size, head and close. */
function useSideHead({
  title,
  eyebrow,
  lede,
  size,
  onClose,
}: {
  title: string;
  eyebrow?: string | undefined;
  lede?: string | undefined;
  size: 'md' | 'lg';
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return {
    open: true,
    placement: 'side' as const,
    size,
    title,
    closeLabel: t('ui.close'),
    onClose,
    ...(eyebrow === undefined ? {} : { eyebrow }),
    ...(lede === undefined ? {} : { lede }),
  };
}

/**
 * A create or edit form in a side dialog: its fields, then Cancel and the
 * one action that commits. `error` shows why the last attempt failed.
 * `done` replaces the form once its work is done, such as a secret shown
 * once, in the same dialog, so the focus still returns to what opened it.
 * On a phone, Back closes it.
 */
export function FormDialog({
  title,
  eyebrow,
  lede,
  size = 'md',
  submitLabel,
  pending,
  canSubmit = true,
  onSubmit,
  onClose,
  done,
  children,
}: {
  title: string;
  eyebrow?: string | undefined;
  lede?: string | undefined;
  /** `lg` for a form beside what it will create (a template's preview). */
  size?: 'md' | 'lg';
  submitLabel: string;
  pending: boolean;
  /** False keeps the action disabled until the form is complete. */
  canSubmit?: boolean;
  onSubmit: () => void;
  onClose: () => void;
  /** What shows once the work is done, with Done to close it. */
  done?: ReactNode;
  /** The fields and the error of the last attempt. */
  children: ReactNode;
}) {
  const { t } = useTranslation();
  useBackCloses(onClose);
  return (
    <Dialog
      {...useSideHead({ title, eyebrow, lede, size, onClose })}
      {...(done === undefined
        ? {
            onSubmit: (event: SyntheticEvent) => {
              // A question in the fields (ConfirmedRemoval's ConfirmDialog)
              // is a form of its own, whose submit bubbles here through
              // React, through its portal too: it is not this form's.
              if (event.target !== event.currentTarget) return;
              event.preventDefault();
              onSubmit();
            },
          }
        : {})}
    >
      {/* The footer is a direct child of the Dialog, never inside a
          fragment or a component of ours: only so does the Dialog pin it
          to the bottom edge, which a phone shows as the screen's foot. */}
      {done ?? <Stack variant="form">{children}</Stack>}
      {done === undefined ? (
        <DialogFooter>
          <Button variant="secondary" onClick={onClose}>
            {t('ui.cancel')}
          </Button>
          <Button type="submit" loading={pending} disabled={!canSubmit}>
            {submitLabel}
          </Button>
        </DialogFooter>
      ) : (
        <DialogFooter>
          <DoneButton onClose={onClose} />
        </DialogFooter>
      )}
    </Dialog>
  );
}

/** The action of a dialog whose work is done, such as one showing a new
 * secret once: one button that closes it, in the dialog's own
 * `DialogFooter`. */
export function DoneButton({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  return <Button onClick={onClose}>{t('ui.done')}</Button>;
}

/** One destructive action of a danger panel. */
export interface Danger {
  /** What it does: the row's title, and the button's label unless `label`
   * says it shorter or more exactly. */
  title: string;
  /** What follows from it, in one or two sentences. */
  body: string;
  label?: string | undefined;
  /** `secondary` for a step that leads to the action, such as signing in
   * again first, or one that only takes the reader out (leave). */
  variant?: 'danger' | 'secondary';
  pending?: boolean;
  /** Why the action is not available now, under its button. */
  note?: string | undefined;
  onClick: () => void;
}

/**
 * The one way the app shows what cannot be undone: at the end of a record's
 * dialog, a settings page or a channel's details, the danger panel with a
 * row per action (what it does, what follows, its button). A button that
 * asks first opens the feature's `ConfirmDialog`, passed as `children`
 * with what went wrong. Actions that are `false` are left out.
 */
export function DangerPanel({
  actions,
  children,
}: {
  actions: readonly (Danger | false | undefined)[];
  /** What went wrong, and the dialogs the buttons open. */
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  const shown = actions.filter((a): a is Danger => Boolean(a));
  if (shown.length === 0) return null;
  return (
    <Panel tone="danger" title={t('ui.danger')} heading={3}>
      <Stack>
        {shown.map((a) => (
          <DangerAction
            key={a.title}
            title={a.title}
            body={a.body}
            {...(a.note ? { note: a.note } : {})}
          >
            <Button
              variant={a.variant ?? 'danger'}
              loading={a.pending ?? false}
              onClick={a.onClick}
            >
              {a.label ?? a.title}
            </Button>
          </DangerAction>
        ))}
        {children}
      </Stack>
    </Panel>
  );
}

/** A removal that takes no arguments, as a record's own delete mutation. */
interface Removal {
  isPending: boolean;
  mutate: (variables: undefined, options: { onSuccess: () => void }) => void;
}

/**
 * The danger panel of a record that is removed at once, without a
 * confirmation, and closes when it is gone. `children` says what went wrong.
 */
export function RemovePanel({
  title,
  body,
  label,
  remove,
  onRemoved,
  children,
}: {
  title: string;
  body: string;
  label?: string;
  remove: Removal;
  onRemoved: () => void;
  children?: ReactNode;
}) {
  return (
    <DangerPanel
      actions={[
        {
          title,
          body,
          label,
          pending: remove.isPending,
          onClick: () => {
            remove.mutate(undefined, { onSuccess: onRemoved });
          },
        },
      ]}
    >
      {children}
    </DangerPanel>
  );
}

/**
 * A danger panel whose one removal asks first: removing a meeting tool,
 * an OAuth client, a label or a workflow. `remove` gets what closes the
 * question once it settled; `error` says what went wrong.
 */
export function ConfirmedRemoval({
  title,
  body,
  label,
  confirmLabel,
  pending,
  choice,
  error,
  remove,
}: {
  title: string;
  body: string;
  /** The panel button's label when the title is too long for it. */
  label?: string | undefined;
  confirmLabel: string;
  pending: boolean;
  /** A choice the removal takes (keep the assistant), under its row. */
  choice?: ReactNode;
  error: ReactNode;
  remove: (close: () => void) => void;
}) {
  const { t } = useTranslation();
  const [asking, setAsking] = useState(false);
  const close = () => {
    setAsking(false);
  };
  return (
    <DangerPanel
      actions={[
        {
          title,
          body,
          label,
          onClick: () => {
            setAsking(true);
          },
        },
      ]}
    >
      {choice}
      {error}
      {/* The question is a form of its own and may be opened from a
          record's form (FormDialog): the portal keeps it out of that form
          until ConfirmDialog portals itself
          (https://github.com/data-insights-ai/storybook/issues/8). */}
      {createPortal(
        <ConfirmDialog
          open={asking}
          tone="danger"
          title={title}
          body={body}
          confirmLabel={confirmLabel}
          cancelLabel={t('ui.cancel')}
          busy={pending}
          onConfirm={() => {
            remove(close);
          }}
          onClose={close}
        />,
        document.body,
      )}
    </DangerPanel>
  );
}
