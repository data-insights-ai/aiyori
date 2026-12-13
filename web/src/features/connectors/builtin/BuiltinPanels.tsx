// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { slot } from '../../slots';
import { useConnectorServers } from '../connectorQueries';
import { OwnApps } from './OwnApps';
import { PartBoundary } from '../../../ui/PartBoundary';

/**
 * Settings → Connectors, the built-in connectors (Google): each one the
 * catalog has shows the panel its feature plugs in for it
 * (`builtinConnectors`), and below it the person's own apps for it while
 * the admin allows them and it is on. A built-in connector no installed
 * feature has a panel for shows nothing. While the catalog loads, or
 * when it failed, every panel shows without its server: its loading
 * state, then the error.
 */
export function BuiltinPanels() {
  const servers = useConnectorServers().data;
  const panels = slot('builtinConnectors');
  if (servers === undefined)
    return panels.map((panel) => (
      <PartBoundary key={panel.connector}>
        <panel.Part server={undefined} />
      </PartBoundary>
    ));
  return servers.flatMap((server) => {
    const panel = panels.find((p) => server.kind === 'builtin' && p.connector === server.name);
    if (!panel) return [];
    return [
      // Keyed by the connector's name, as while loading: the panel stays
      // the same one when the catalog arrives.
      <PartBoundary key={panel.connector}>
        <panel.Part server={server} />
      </PartBoundary>,
      server.ownApps && server.enabled && (
        <OwnApps
          key={`${server.id}-own`}
          server={server}
          {...(panel.ownApps ? { provider: panel.ownApps } : {})}
        />
      ),
    ];
  });
}
