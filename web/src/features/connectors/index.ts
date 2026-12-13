// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Connectors: the catalog of servers, what is bound to a scope and the
// connections that sign in to them; a channel's AI settings show its own.
// A built-in connector (Google) is a person's accounts, which a feature
// shows through its panel (slot builtinConnectors) and other features ask
// for by its name, and the installation's OAuth client.
export { ConnectionPanel } from './ConnectionPanel';
export { ConnectorError } from './ConnectorError';
export { ConnectorPanel } from './ConnectorPanel';
export {
  type ConnectorConnection,
  type ConnectorServer,
  useConnectorServers,
  useDisconnect,
  useUpdateConnection,
} from './connectorQueries';
export {
  fetchBuiltinAccounts,
  InstallationApp,
  useBuiltinConnector,
  useConnectBuiltin,
  useInstallationApp,
  useOwnApps,
} from './builtin';
