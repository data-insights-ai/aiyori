// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, ChoiceGroup } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { useConnectorServers } from '../../connectors';

export type ConnectorLimit = components['schemas']['AssistantConnectorLimit'];

/** No limit: every connector the asker connected. */
export const noLimit: ConnectorLimit = { limited: false, connectors: [] };

/** Whether two limits allow the same. */
export function sameLimit(a: ConnectorLimit, b: ConnectorLimit) {
  if (a.limited !== b.limited) return false;
  return !a.limited || [...a.connectors].sort().join() === [...b.connectors].sort().join();
}

/** The connectors an assistant may use, in words: all its asker
 * connected, none, or their titles in the catalog. */
export function useLimitText(limit: ConnectorLimit) {
  const { t } = useTranslation();
  const servers = useConnectorServers().data ?? [];
  if (!limit.limited) return t('assistants.connectors.all');
  if (limit.connectors.length === 0) return t('assistants.connectors.none');
  return limit.connectors
    .map((id) => servers.find((s) => s.id === id)?.title ?? t('assistants.connectors.gone'))
    .join(', ');
}

/** Limits the connectors an assistant may use to some of the catalog's,
 * or lets it use every one its asker connected. A limit only narrows. */
export function ConnectorLimitField({
  id,
  value,
  onChange,
}: {
  id: string;
  value: ConnectorLimit;
  onChange: (limit: ConnectorLimit) => void;
}) {
  const { t } = useTranslation();
  const servers = useConnectorServers().data ?? [];
  return (
    <>
      <Checkbox
        id={`${id}-limit`}
        label={t('assistants.connectors.limit')}
        description={t('assistants.connectors.limitHint')}
        checked={value.limited}
        onChange={(event) => {
          onChange({ limited: event.target.checked, connectors: value.connectors });
        }}
      />
      {value.limited && (
        <ChoiceGroup
          legend={t('assistants.connectors.legend')}
          name={`${id}-connectors`}
          appearance="list"
          multiple
          hint={servers.length === 0 ? t('assistants.connectors.emptyCatalog') : ''}
          value={value.connectors}
          options={servers.map((s) => ({ value: s.id, label: s.title }))}
          onChange={(connectors) => {
            onChange({ limited: true, connectors });
          }}
        />
      )}
    </>
  );
}
