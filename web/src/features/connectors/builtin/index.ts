// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Built-in connectors (Google): their panels on the person's connectors
// page with people's own apps, the installation's OAuth client in the
// administration, and the accounts other features (calls, draft help)
// ask for by the connector's name.
export { BuiltinPanels } from './BuiltinPanels';
export { fetchBuiltinAccounts, useBuiltinConnector, useConnectBuiltin } from './builtinQueries';
export { InstallationApp } from './InstallationApp';
export { useInstallationApp } from './installationAppQueries';
export { useOwnApps } from './ownAppQueries';
