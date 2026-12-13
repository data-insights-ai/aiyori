// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Checkbox,
  ChoiceGroup,
  DataTable,
  TableBody,
  TableCell,
  TableColumn,
  TableHead,
  TableRow,
  TextArea,
  TextField,
} from '@data-insights-ai/ui';

import type { FieldValues, UIComponent } from './interactionQueries';

/** What every part of a form needs: the components by id, the fields'
 * values, whether it takes answers, and what a press does. */
export type FormFrame = {
  byId: ReadonlyMap<string, UIComponent>;
  idPrefix: string;
  values: FieldValues;
  setValue: (name: string, value: FieldValues[string]) => void;
  answerable: boolean;
  busy: boolean;
  onAction: (action: string) => void;
  tableCaption: string;
};

/** One component of Aiyori's catalog, from the design system; the
 * server refused every other one, and one it does not know shows nothing. */
export function Part({ id, frame }: { id: string; frame: FormFrame }) {
  const c = frame.byId.get(id);
  if (!c) return null;
  switch (c.component) {
    case 'Column':
    case 'Row':
      return (
        <div className={c.component === 'Row' ? 'msg-form-row' : 'msg-form-column'}>
          {(c.children ?? []).map((child) => (
            <Part key={child} id={child} frame={frame} />
          ))}
        </div>
      );
    case 'Text':
      // A heading sits under the day's h2 of the message list.
      return c.variant === 'heading' ? (
        <h3 className="msg-form-text msg-form-heading">{c.text}</h3>
      ) : (
        <p className={`msg-form-text msg-form-${c.variant ?? 'body'}`}>{c.text}</p>
      );
    case 'Divider':
      return <hr className="msg-form-divider" />;
    case 'Table':
      return <FormTable c={c} caption={frame.tableCaption} />;
    case 'Button':
      return <FormButton c={c} frame={frame} />;
    default:
      return <Field c={c} frame={frame} />;
  }
}

function FormButton({ c, frame }: { c: UIComponent; frame: FormFrame }) {
  const variant = c.variant === 'primary' || c.variant === 'danger' ? c.variant : 'secondary';
  return (
    <Button
      type="button"
      variant={variant}
      disabled={!frame.answerable}
      loading={frame.busy}
      onClick={() => {
        frame.onAction(c.action ?? '');
      }}
    >
      {c.label}
    </Button>
  );
}

function FormTable({ c, caption }: { c: UIComponent; caption: string }) {
  return (
    <DataTable caption={caption}>
      <TableHead>
        {(c.columns ?? []).map((col, i) => (
          // Columns may repeat a name; their place is their key.
          <TableColumn key={i}>{col}</TableColumn>
        ))}
      </TableHead>
      <TableBody>
        {(c.rows ?? []).map((row, r) => (
          <TableRow key={r}>
            {row.map((cell, i) => (
              <TableCell key={i}>{cell}</TableCell>
            ))}
          </TableRow>
        ))}
      </TableBody>
    </DataTable>
  );
}

/** A TextField, CheckBox or ChoicePicker, labelled for everyone; read
 * only once the form takes no answer from the caller. */
function Field({ c, frame }: { c: UIComponent; frame: FormFrame }) {
  const name = c.name ?? '';
  const id = `${frame.idPrefix}-${c.id}`;
  const value = frame.values[name] ?? {};
  const label = c.label ?? '';
  const disabled = !frame.answerable;
  const required = c.required === true;
  if (c.component === 'CheckBox')
    return (
      <Checkbox
        id={id}
        label={label}
        checked={value.checked === true}
        disabled={disabled}
        onChange={(e) => {
          frame.setValue(name, { checked: e.target.checked });
        }}
      />
    );
  if (c.component === 'ChoicePicker') return <Choice c={c} id={id} frame={frame} />;
  const text = {
    id,
    label,
    required,
    readOnly: disabled,
    maxLength: c.maxLength ?? 2000,
    value: value.text ?? '',
  };
  return c.multiline === true ? (
    <TextArea
      {...text}
      onChange={(e) => {
        frame.setValue(name, { text: e.target.value });
      }}
    />
  ) : (
    <TextField
      {...text}
      onChange={(e) => {
        frame.setValue(name, { text: e.target.value });
      }}
    />
  );
}

function Choice({ c, id, frame }: { c: UIComponent; id: string; frame: FormFrame }) {
  const name = c.name ?? '';
  const selected = frame.values[name]?.selected ?? [];
  const common = {
    legend: c.label ?? '',
    name: id,
    options: c.options ?? [],
    required: c.required === true,
    disabled: !frame.answerable,
  };
  return c.multiple === true ? (
    <ChoiceGroup
      {...common}
      multiple
      value={selected}
      onChange={(next: string[]) => {
        frame.setValue(name, { selected: next });
      }}
    />
  ) : (
    <ChoiceGroup
      {...common}
      value={selected[0] ?? ''}
      onChange={(next: string) => {
        frame.setValue(name, { selected: [next] });
      }}
    />
  );
}
