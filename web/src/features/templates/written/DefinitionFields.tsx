// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Section, Stack, TextArea, TextField } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { useLanguageName } from '../texts';
import { type PartOf, type PartText, isLong, namesOf, textsOf, withValue } from './definitionTexts';
import type { Definition } from './queries';

const languages = ['en', 'de', 'es'] as const;

/**
 * Every text of a definition as a field: its title, summary and the
 * labels of its values in each language it has, then what each part says,
 * so whoever shares a setup reads all of it and takes out what should
 * stay. The names that link its steps and rows show below, to read.
 */
export function DefinitionFields({
  definition,
  onChange,
}: {
  definition: Definition;
  onChange: (definition: Definition) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const languageName = useLanguageName();
  const written = languages.filter((l) => definition.texts[l]);
  const texts = textsOf(definition);
  const groups: { part: PartOf; title: string }[] = [
    ...((definition.parameters ?? []).length > 0
      ? [{ part: 'parameters' as const, title: t('templates.written.values') }]
      : []),
    ...definition.parts.map(({ kind }, part) => ({
      part,
      title: t(`templates.applied.kind.${kind}`),
    })),
  ];
  return (
    <Stack gap={24}>
      <TextField
        id={`${id}-id`}
        label={t('templates.written.id')}
        hint={t('templates.written.idHint')}
        required
        value={definition.id}
        onChange={(e) => {
          onChange({ ...definition, id: e.target.value });
        }}
      />
      {written.map((l) => (
        <Section
          key={l}
          title={written.length > 1 ? languageName(l) : t('templates.written.shown')}
          heading={3}
        >
          <LanguageFields
            id={`${id}-${l}`}
            texts={definition.texts[l]}
            onChange={(path, value) => {
              onChange(withValue(definition, ['texts', l, ...path], value));
            }}
          />
        </Section>
      ))}
      {groups.map(({ part, title }) => (
        <Section key={part} title={title} heading={3}>
          <Stack variant="form">
            {texts
              .filter((x) => x.part === part)
              .map((x) => (
                <PartField
                  key={x.path.join('/')}
                  id={`${id}-${x.path.join('-')}`}
                  text={x}
                  onChange={(value) => {
                    onChange(withValue(definition, x.path, value));
                  }}
                />
              ))}
            <LinkingNames names={namesOf(definition, part)} />
          </Stack>
        </Section>
      ))}
    </Stack>
  );
}

/** The names that link a part's steps and rows, to read alone. */
function LinkingNames({ names }: { names: readonly string[] }) {
  const { t } = useTranslation();
  if (names.length === 0) return null;
  return (
    <FactList layout="rows">
      <Fact label={t('templates.written.names')}>{names.join(', ')}</Fact>
    </FactList>
  );
}

function LanguageFields({
  id,
  texts,
  onChange,
}: {
  id: string;
  texts: Definition['texts']['en'];
  onChange: (path: string[], value: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <Stack variant="form">
      <TextField
        id={`${id}-title`}
        label={t('templates.written.title')}
        required
        value={texts?.title ?? ''}
        onChange={(e) => {
          onChange(['title'], e.target.value);
        }}
      />
      <TextArea
        id={`${id}-summary`}
        label={t('templates.written.summary')}
        required
        rows={2}
        value={texts?.summary ?? ''}
        onChange={(e) => {
          onChange(['summary'], e.target.value);
        }}
      />
      {Object.entries(texts?.parameters ?? {}).map(([name, label]) => (
        <TextField
          key={name}
          id={`${id}-label-${name}`}
          label={t('templates.written.labelOf', { name })}
          required
          value={label}
          onChange={(e) => {
            onChange(['parameters', name], e.target.value);
          }}
        />
      ))}
    </Stack>
  );
}

function PartField({
  id,
  text,
  onChange,
}: {
  id: string;
  text: PartText;
  onChange: (value: string) => void;
}) {
  const { t, i18n } = useTranslation();
  // A field of a step is called as in the builder; one no text names yet,
  // or a value of a row, by its key.
  const known = [`templates.written.field.${text.field}`, `workflows.field.${text.field}`];
  const key = known.find((k) => i18n.exists(k));
  const label = [key ? t(key) : text.field, text.nth].filter(Boolean).join(' ');
  if (!isLong(text.field))
    return (
      <TextField
        id={id}
        label={label}
        value={text.value}
        onChange={(e) => {
          onChange(e.target.value);
        }}
      />
    );
  return (
    <TextArea
      id={id}
      label={label}
      rows={6}
      value={text.value}
      onChange={(e) => {
        onChange(e.target.value);
      }}
    />
  );
}
