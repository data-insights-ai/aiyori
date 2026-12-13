// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Connectors' part of the mock server: the catalog, the connectors, the
// connections with their sign-ins and the installation's apps. The
// identity mock's reset starts them over, through the assistants'
// (resetAssistantMock), all but Ada's Google accounts, which this reset
// clears too.
import { connectorHandlers, resetConnectorMock } from './connectors';
import { installationAppHandlers, resetInstallationApps } from './installationApps';

export const handlers = [...connectorHandlers, ...installationAppHandlers];

export function reset() {
  resetConnectorMock(true);
  resetInstallationApps();
}
