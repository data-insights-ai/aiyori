// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextField } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

/** The handle and name fields of a group, for creating and renaming. */
export function GroupFields({
  id,
  handle,
  name,
  onHandle,
  onName,
}: {
  id: string;
  handle: string;
  name: string;
  onHandle: (value: string) => void;
  onName: (value: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <TextField
        id={`${id}-handle`}
        label={t('groups.handle')}
        hint={t('groups.handleHint')}
        value={handle}
        onChange={(event) => {
          onHandle(event.target.value);
        }}
        required
        maxLength={41}
        autoComplete="off"
        spellCheck={false}
      />
      <TextField
        id={`${id}-name`}
        label={t('groups.name')}
        value={name}
        onChange={(event) => {
          onName(event.target.value);
        }}
        required
        maxLength={100}
      />
    </>
  );
}
