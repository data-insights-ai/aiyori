// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Select } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FormDialog } from '../../../ui/page/dialogs';
import type { LiveBlockParams } from '../../slots';
import { isEntriesParams, kinds, states } from './entriesParams';

/** Asks which entries a block shows: of the document's channel, or of the
 * one it names already. */
export function EntriesSettings({
  channelId,
  params,
  onDone,
  onClose,
}: {
  channelId: string;
  params: LiveBlockParams | undefined;
  onDone: (params: LiveBlockParams) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const before = params && isEntriesParams(params) ? params : { channelId };
  const [kind, setKind] = useState<string>(before.kind ?? '');
  const [state, setState] = useState<string>(before.state ?? '');
  const [open, setOpen] = useState(before.open ?? false);
  return (
    <FormDialog
      title={t('memory.live.title')}
      submitLabel={t('memory.live.show')}
      pending={false}
      onSubmit={() => {
        onDone({
          channelId: before.channelId,
          ...(kind ? { kind } : {}),
          ...(state ? { state } : {}),
          ...(open ? { open } : {}),
        });
      }}
      onClose={onClose}
    >
      <Select
        id={`${id}-kind`}
        label={t('memory.live.kind')}
        value={kind}
        onChange={(event) => {
          setKind(event.target.value);
        }}
      >
        <option value="">{t('memory.live.all')}</option>
        {kinds.map((k) => (
          <option key={k} value={k}>
            {t(`memory.kind.${k}`)}
          </option>
        ))}
      </Select>
      <Select
        id={`${id}-state`}
        label={t('memory.live.which')}
        value={state}
        onChange={(event) => {
          setState(event.target.value);
        }}
      >
        <option value="">{t('memory.live.state.inEffect')}</option>
        {states.map((s) => (
          <option key={s} value={s}>
            {t(`memory.live.state.${s}`)}
          </option>
        ))}
      </Select>
      <Checkbox
        id={`${id}-open`}
        label={t('memory.live.openOnly')}
        checked={open}
        onChange={(event) => {
          setOpen(event.target.checked);
        }}
      />
    </FormDialog>
  );
}
