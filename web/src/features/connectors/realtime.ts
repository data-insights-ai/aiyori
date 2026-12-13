// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { connectorKeys } from './connectorQueries';

/** A catalog entry's change makes the catalog stale, with the connectors
 * that go with a deleted one; a connector's change or removal (connector.updated) the
 * lists of connectors; a connection's the lists of connections; an own app's the apps. The skills they
 * bring or take are the assistant feature's. */
const connectorEvents: Partial<Record<string, QueryKey[]>> = {
  'connector_server.updated': [connectorKeys.all],
  'connector.updated': [connectorKeys.lists],
  'connector_connection.updated': [connectorKeys.connections],
  'connector_app.updated': [connectorKeys.apps],
};

/** The queries a connectors event makes stale; undefined for other events. */
export function connectorEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  return connectorEvents[event.type];
}
