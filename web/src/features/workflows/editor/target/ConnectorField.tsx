// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { useConnectorServers } from '../../../connectors';
import { type FieldProps, useEditing } from '../context';
import { NamedField } from './NamedField';

/** A connector of the catalog whose tool a step calls. A built-in one
 * works with a person's accounts, so only a workflow of one's own has it;
 * whether the workflow's channel may use the others the server checks. */
export function ConnectorField(props: FieldProps) {
  const { t } = useTranslation();
  const { home } = useEditing();
  const servers = useConnectorServers();
  return (
    <NamedField
      field={props}
      offered={servers.data
        ?.filter((s) => s.kind !== 'builtin' || (s.enabled && home.scope === 'person'))
        .map((s) => ({ id: s.id, name: s.title }))}
      unknown={t('workflows.editor.unknownConnector')}
      none={t('workflows.editor.noConnector')}
    />
  );
}
