// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup, DetailSection, DetailSectionForm } from '@data-insights-ai/ui';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

/**
 * A group of settings, the one way every section and dialog saves them:
 * read first as facts, then Edit opens the fields in place with Cancel
 * and Save, and the focus returns to Edit. Its heading is an h3, under
 * a section's or a dialog's h2 unless `heading` says otherwise. `onEdit` starts the fields
 * from the stored values; `onSave` gets `done`, to call once saved.
 */
export function SettingsSection({
  title,
  heading = 3,
  editLabel,
  saveLabel,
  facts,
  onEdit,
  onSave,
  saving,
  kept,
  children,
}: {
  title: string;
  heading?: 2 | 3 | 4;
  /** Edit's label, "Edit" unless the section says more. */
  editLabel?: string | undefined;
  saveLabel?: string | undefined;
  /** What is stored, in words. */
  facts: ReactNode;
  onEdit: () => void;
  onSave: (done: () => void) => void;
  saving: boolean;
  /** Edits kept beyond this page (useKeptState): whether there are any,
   * which shows the fields, and how to forget them. */
  kept?: { editing: boolean; forget: () => void };
  /** The fields and the error of the last attempt. */
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const editing = kept ? kept.editing : open;
  const done = () => {
    if (kept) kept.forget();
    else setOpen(false);
  };
  return (
    <DetailSection
      title={title}
      heading={heading}
      editLabel={editLabel ?? t('ui.edit')}
      editing={editing}
      onEdit={() => {
        onEdit();
        setOpen(true);
      }}
    >
      {facts}
      <DetailSectionForm
        saveLabel={saveLabel ?? t('ui.save')}
        cancelLabel={t('ui.cancel')}
        saving={saving}
        onCancel={done}
        onSubmit={() => {
          onSave(done);
        }}
      >
        {children}
      </DetailSectionForm>
    </DetailSection>
  );
}

/** How a section saves: a mutation of TanStack Query. */
interface Saving<C> {
  mutate: (change: C, options: { onSuccess: () => void }) => void;
  reset: () => void;
  isPending: boolean;
}

/**
 * A section's form: the draft starts from the stored values on each
 * Edit, and Save sends the change the draft makes. The change is made on
 * `base`, the values the draft started from, never on `stored`, which an
 * event of someone else's change has moved on meanwhile: their version
 * number, or their value of a field left alone, would pass for the
 * person's own. `section` goes onto SettingsSection; restart starts the
 * draft anew from values read again after a conflict.
 */
export function useSettingsDraft<S, D extends object, C extends object>(
  stored: S,
  draftOf: (stored: S) => D,
  changeOf: (draft: D, base: S) => C,
  save: Saving<C>,
) {
  const [base, setBase] = useState(stored);
  const [draft, setDraft] = useState(() => draftOf(stored));
  const restart = (from: S) => {
    setBase(from);
    setDraft(draftOf(from));
    save.reset();
  };
  return {
    draft,
    set: (patch: Partial<D>) => {
      setDraft((d) => ({ ...d, ...patch }));
    },
    restart,
    section: {
      onEdit: () => {
        restart(stored);
      },
      onSave: (done: () => void) => {
        const change = changeOf(draft, base);
        if (Object.keys(change).length === 0) done();
        else save.mutate(change, { onSuccess: done });
      },
      saving: save.isPending,
    },
  };
}

/** The change of settings the server changes field by field (a PATCH):
 * only the fields the person edited, so what someone else changed
 * meanwhile stays. */
export function onlyEdited<S, D, C extends object>(
  draftOf: (stored: S) => D,
  changeOf: (draft: D) => C,
): (draft: D, base: S) => Partial<C> {
  return (draft, base) => {
    const before = changeOf(draftOf(base)) as Record<string, unknown>;
    const edited = Object.entries(changeOf(draft)).filter(
      ([key, value]) => JSON.stringify(value) !== JSON.stringify(before[key]),
    );
    return Object.fromEntries(edited) as Partial<C>;
  };
}

/** A section's mode, one of a list, each with its name and what it does. */
export function ModeChoice<M extends string>({
  name,
  legend,
  label,
  hint,
  modes,
  value,
  onChange,
}: {
  name: string;
  legend: string;
  label: (mode: M) => string;
  hint: (mode: M) => string;
  modes: readonly M[];
  value: M;
  onChange: (mode: M) => void;
}) {
  return (
    <ChoiceGroup
      name={name}
      legend={legend}
      appearance="list"
      value={value}
      onChange={(v) => {
        onChange(v as M);
      }}
      options={modes.map((m) => ({
        value: m,
        label: label(m),
        description: hint(m),
      }))}
    />
  );
}
