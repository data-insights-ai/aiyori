// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { useAssistants } from '../../../assistant';
import { useChannel, useTitle } from '../../../chat';
import { NamedPerson } from '../../../chat/markdown';
import { useConnectorServers } from '../../../connectors';
import { useAudienceText, useDataSet } from '../../../datasets';
import { useMe } from '../../../identity';
import { usePersonLookup } from '../../../people/directory';
import { useStoredWorkflow } from '../queries';

// What a workflow names, by its name; one the reader cannot read stays its
// id, so it is never left out.

export function Place({ id }: { id: string }) {
  const channel = useChannel(id).data;
  const title = useTitle();
  const me = useMe().data?.id ?? '';
  return <>{channel ? title(channel, me) : id}</>;
}

export function Agent({ id }: { id: string }) {
  const agents = useAssistants();
  const lookup = usePersonLookup();
  const hosted = agents.data?.find((a) => a.id === id);
  return <>{(hosted ?? lookup(id))?.displayName ?? id}</>;
}

export function Connector({ id }: { id: string }) {
  const servers = useConnectorServers();
  return <>{servers.data?.find((s) => s.id === id)?.title ?? id}</>;
}

export function People({ ids }: { ids: readonly string[] }) {
  const lookup = usePersonLookup();
  return <>{ids.map((id) => lookup(id)?.displayName ?? id).join(', ')}</>;
}

export function Person({ id }: { id: string }) {
  return <People ids={[id]} />;
}

/** A workflow another one starts. */
export function StartedWorkflow({ id }: { id: string }) {
  return <>{useStoredWorkflow(id, true).data?.name ?? id}</>;
}

/** A data set and, where the reader may know it, who sees its rows. */
export function FilledDataSet({ id }: { id: string }) {
  const { t } = useTranslation();
  const sees = useAudienceText();
  const found = useDataSet(id, true).data;
  if (!found?.name) return <>{id}</>;
  return (
    <>
      {found.audience
        ? t('workflows.draft.dataSet', { name: found.name, sees: sees(found) })
        : found.name}
    </>
  );
}

const token = /(<[@#](?:group:)?[0-9a-f-]{36}>|<@(?:channel|here)>)/gi;

/** A text as it is written, but for its mentions and channels, which stand
 * there by name. */
export function NamingText({ text }: { text: string }) {
  return (
    <>
      {text.split(token).map((part, i) => {
        // Every second part is what the pattern matched.
        if (i % 2 === 0) return part;
        const id = part.slice(2, -1);
        return part.startsWith('<#') ? (
          <span key={i}>
            #<Place id={id} />
          </span>
        ) : (
          <NamedPerson key={i} userId={id} />
        );
      })}
    </>
  );
}

/** A value of a proposal's foreignInput (WorkflowForeignInput.value). */
export function MarkedValue({ value }: { value: string }) {
  const [, kind, id = '', tool] =
    /^(workflow|dataSet|connector):([0-9a-f-]{36})(?:\/(.*))?$/s.exec(value) ?? [];
  if (kind === 'workflow') return <StartedWorkflow id={id} />;
  if (kind === 'dataSet') return <FilledDataSet id={id} />;
  if (kind === 'connector')
    return (
      <>
        <Connector id={id} />: {tool}
      </>
    );
  return <NamingText text={value} />;
}
