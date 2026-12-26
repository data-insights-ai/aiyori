// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { AssistantChoice } from '../queries';

/** Whose assistant the template uses: a new one of the caller's or, for
 * an admin, of the organization, or one that exists. */
export type AssistantMode = 'me' | 'organization' | 'existing';

export interface AssistantDraft {
  mode: AssistantMode;
  provider: string;
  model: string;
  agentId: string;
}

/** The assistant choice as the API takes it. */
export function assistantChoice(d: AssistantDraft): AssistantChoice {
  if (d.mode === 'existing') return { agentId: d.agentId };
  return { owner: d.mode, provider: d.provider, model: d.model };
}
