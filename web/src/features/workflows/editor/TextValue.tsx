// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Completion, CompletingTextArea } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { Reference } from './draft';
import type { FieldProps } from './context';

/** A value's name in words: "Trigger: author", "Step ask: answered by". */
export function useReferenceLabel() {
  const { t } = useTranslation();
  return (r: Reference) => {
    const value = r.label ?? t(`workflows.value.${r.name}`);
    return r.step === undefined
      ? t('workflows.editor.fromTrigger', { value })
      : t('workflows.editor.fromStep', { step: r.step, value });
  };
}

/** The open reference before the caret: "{{" and what follows it. */
const openReference = /\{\{\s*([\w.]*)$/;

/**
 * A text that may name values of the trigger and earlier steps: typing
 * "{{" opens the list of them, which writes the chosen one as
 * {{trigger.author}} or {{steps.ask.answeredBy}}; the keyboard owns the
 * list (arrows, Enter or Tab, Escape), and the text stays a textbox.
 */
export function ReferenceText({ id, field, value, set, text, references }: FieldProps) {
  const { t } = useTranslation();
  const label = useReferenceLabel();
  const suggest = (typed: string, caret: number): Completion | undefined => {
    const open = openReference.exec(typed.slice(0, caret));
    if (!open) return undefined;
    const part = (open[1] ?? '').toLowerCase();
    const items = references
      .filter((r) => r.ref.toLowerCase().includes(part))
      .map((r) => ({ value: r.ref, label: label(r), meta: `{{${r.ref}}}` }));
    if (items.length === 0) return undefined;
    return {
      items,
      apply: (ref) => {
        const before = typed.slice(0, open.index) + `{{${ref}}}`;
        // A closing pair the person typed already is taken over, not doubled.
        const after = typed.slice(caret).replace(/^\s*\}\}/, '');
        return { text: before + after, caret: before.length };
      },
    };
  };
  return (
    <CompletingTextArea
      id={id}
      {...text}
      hint={
        text.hintTone === 'error'
          ? text.hint
          : [text.hint, t('workflows.editor.referenceHint', { open: '{{' })]
              .filter(Boolean)
              .join(' ')
      }
      required={field.required}
      value={typeof value === 'string' ? value : ''}
      onValueChange={set}
      suggest={suggest}
      suggestionsLabel={t('workflows.editor.values')}
      suggestionsCount={(count) => t('workflows.editor.valueCount', { count })}
      rows={3}
    />
  );
}
