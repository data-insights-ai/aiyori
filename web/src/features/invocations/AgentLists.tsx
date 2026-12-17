// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { PartBoundary } from '../../ui/PartBoundary';
import { slot } from '../slots';

/** Every kind of agent's records on an Agents page (slot agentLists):
 * the assistants (assistant) and the service accounts (identity), each
 * with its own dialog. */
export function AgentLists({ place }: { place: 'settings' | 'admin' }) {
  return (
    <>
      {slot('agentLists')
        .filter((l) => l.place === place)
        .map(({ Part }, i) => (
          <PartBoundary key={i}>
            <Part />
          </PartBoundary>
        ))}
    </>
  );
}
