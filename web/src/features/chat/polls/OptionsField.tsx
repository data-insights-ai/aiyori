// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, ChoiceGroup, TextField } from '@data-insights-ai/ui';
import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { fewestOptions, longestOption, type PollDraft, type Problems } from './pollDraft';

type Options = PollDraft['options'];

/** A change of the options, and the key of the option whose field takes
 * the focus after it, if any. */
type Edit = { next: Options; focused?: string };

/** The option at `from` moved by one; at the list's end its button stops,
 * so its field takes the focus. */
function moved(options: Options, from: number, by: -1 | 1): Edit {
  const next = [...options];
  const [o] = next.splice(from, 1);
  if (!o) return { next: options };
  const to = from + by;
  next.splice(to, 0, o);
  return to === 0 || to === next.length - 1 ? { next, focused: o.key } : { next };
}

/** The option at `at` removed; the field after it takes the focus. */
function removed(options: Options, at: number): Edit {
  const next = options.filter((_, i) => i !== at);
  const after = next[Math.min(at, next.length - 1)];
  return after ? { next, focused: after.key } : { next };
}

/**
 * A poll's options: one field each, moved up or down and removed with
 * buttons, and Add option up to the workspace's most. `focus` hands the
 * focus on by element id once the list changed: to a new option's field,
 * to the field after a removed one, and to a moved option's field when
 * its button stops at the list's end.
 */
export function OptionsField({
  idPrefix,
  options,
  most,
  problems,
  onChange,
  focus,
}: {
  idPrefix: string;
  options: Options;
  most: number;
  problems: Problems;
  onChange: (next: Options) => void;
  focus: (id: string) => void;
}) {
  const { t } = useTranslation();
  const fieldId = (key: string) => `${idPrefix}-option-${key}`;
  const apply = ({ next, focused }: Edit) => {
    onChange(next);
    if (focused !== undefined) focus(fieldId(focused));
  };
  return (
    <ChoiceGroup
      legend={t('chat.pollDialog.options')}
      required
      hint={t('chat.pollDialog.optionsHint', { fewest: fewestOptions, most })}
    >
      <ol className="poll-dialog-options">
        {options.map((o, i) => {
          const problem = problems[`option-${o.key}`];
          return (
            <li key={o.key}>
              <TextField
                id={fieldId(o.key)}
                label={t('chat.pollDialog.option', { n: i + 1 })}
                value={o.text}
                maxLength={longestOption}
                aria-required
                {...(problem
                  ? { hint: t(`chat.pollDialog.${problem}`), hintTone: 'error' as const }
                  : {})}
                onChange={(e) => {
                  const text = e.target.value;
                  onChange(options.map((x) => (x.key === o.key ? { ...x, text } : x)));
                }}
              >
                {/* Beside the label, so they stay on its line whatever the
                    field's hint says. */}
                <OptionTools
                  n={i + 1}
                  count={options.length}
                  onMove={(by) => {
                    apply(moved(options, i, by));
                  }}
                  onRemove={() => {
                    apply(removed(options, i));
                  }}
                />
              </TextField>
            </li>
          );
        })}
      </ol>
      {options.length < most && (
        <AddOption
          onAdd={() => {
            const key = crypto.randomUUID();
            apply({ next: [...options, { key, text: '' }], focused: key });
          }}
        />
      )}
    </ChoiceGroup>
  );
}

function AddOption({ onAdd }: { onAdd: () => void }) {
  const { t } = useTranslation();
  return (
    <div>
      <Button type="button" variant="secondary" size="sm" onClick={onAdd}>
        <Plus aria-hidden />
        {t('chat.pollDialog.add')}
      </Button>
    </div>
  );
}

/** The nth option's buttons: up, down and remove, named with its place. */
function OptionTools({
  n,
  count,
  onMove,
  onRemove,
}: {
  n: number;
  count: number;
  onMove: (by: -1 | 1) => void;
  onRemove: () => void;
}) {
  const { t } = useTranslation();
  const tool = (label: string, icon: ReactNode, disabled: boolean, onClick: () => void) => (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      iconOnly
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={onClick}
    >
      {icon}
    </Button>
  );
  return (
    <div className="poll-dialog-option-tools">
      {tool(t('chat.pollDialog.moveUp', { n }), <ArrowUp aria-hidden />, n === 1, () => {
        onMove(-1);
      })}
      {tool(t('chat.pollDialog.moveDown', { n }), <ArrowDown aria-hidden />, n === count, () => {
        onMove(1);
      })}
      {tool(
        t('chat.pollDialog.remove', { n }),
        <X aria-hidden />,
        count <= fewestOptions,
        onRemove,
      )}
    </div>
  );
}
