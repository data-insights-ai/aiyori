// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Fact, Stack, TextField } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

/** What the form holds of a bearer token: a new one typed, or its
 * removal. The token itself is never read back from the server. */
export interface BearerEdit {
  token: string;
  remove: boolean;
}

export const noBearerEdit: BearerEdit = { token: '', remove: false };

/** The request's bearerToken: absent keeps the token, empty removes it,
 * else it sets a new one. */
export function bearerTokenOf(edit: BearerEdit): string | undefined {
  if (edit.remove) return '';
  return edit.token.trim() === '' ? undefined : edit.token;
}

/** Whether a bearer token is set, as a fact beside the URL. */
export function BearerTokenFact({ set }: { set: boolean }) {
  const { t } = useTranslation();
  return (
    <Fact label={t('integrations.bearer.status')}>
      {t(set ? 'integrations.bearer.isSet' : 'integrations.bearer.notSet')}
    </Fact>
  );
}

/**
 * The optional bearer token some receivers require (Grok Bot's routines),
 * sent as `Authorization: Bearer …` beside the signature. Write-only: a
 * set token shows as set, a new one replaces it, and a new URL needs it
 * again, as the server requires.
 */
export function BearerTokenField({
  id,
  set,
  urlChanged,
  value,
  onChange,
}: {
  id: string;
  set: boolean;
  urlChanged: boolean;
  value: BearerEdit;
  onChange: (value: BearerEdit) => void;
}) {
  const { t } = useTranslation();
  const again = set && urlChanged && !value.remove;
  const hint = !set
    ? t('integrations.bearer.hint')
    : again
      ? t('integrations.bearer.again')
      : t('integrations.bearer.keep');
  return (
    <Stack gap={8}>
      <TextField
        id={`${id}-bearer`}
        label={t('integrations.bearer.label')}
        hint={hint}
        type="password"
        autoComplete="off"
        value={value.token}
        disabled={value.remove}
        required={again}
        maxLength={4096}
        mono
        onChange={(event) => {
          onChange({ token: event.target.value, remove: false });
        }}
      />
      {set && (
        <Checkbox
          id={`${id}-bearer-remove`}
          label={t('integrations.bearer.remove')}
          checked={value.remove}
          onChange={(event) => {
            onChange({ token: '', remove: event.target.checked });
          }}
        />
      )}
    </Stack>
  );
}
