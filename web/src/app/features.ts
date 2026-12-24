// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The web app's module list, as internal/app/features lists the server's:
// every feature's manifest, in order. The order is the order of their
// entries in a slot: of the sections in a group, of a conversation's tabs,
// of a message's parts. Adding a feature is its folder and its line here.
import { assistant } from '../features/assistant/manifest';
import { connectors } from '../features/connectors/manifest';
import { files } from '../features/files/manifest';
import { audit } from '../features/audit/manifest';
import { chat } from '../features/chat/manifest';
import { compliance } from '../features/compliance/manifest';
import { groups } from '../features/groups/manifest';
import { holds } from '../features/holds/manifest';
import { identity } from '../features/identity/manifest';
import { imports } from '../features/imports/manifest';
import { integrations } from '../features/integrations/manifest';
import { invocations } from '../features/invocations/manifest';
import { memory } from '../features/memory/manifest';
import { notify } from '../features/notify/manifest';
import { previews } from '../features/previews/manifest';
import { people } from '../features/people/manifest';
import { scheduledmessages } from '../features/scheduledmessages/manifest';
import { scim } from '../features/scim/manifest';
import { delivery } from '../features/delivery/manifest';
import { dictation } from '../features/dictation/manifest';
import { scanning } from '../features/scanning/manifest';
import { datasets } from '../features/datasets/manifest';
import { documents } from '../features/documents/manifest';
import { drafts } from '../features/drafts/manifest';
import { emoji } from '../features/emoji/manifest';
import { encryption } from '../features/encryption/manifest';
import { gifs } from '../features/gifs/manifest';
import { google } from '../features/google/manifest';
import { meetings } from '../features/meetings/manifest';
import { shares } from '../features/shares/manifest';
import { reminders } from '../features/reminders/manifest';
import { search } from '../features/search/manifest';
import { type FeatureManifest, installFeatures } from '../features/slots';
import { workspace } from '../features/workspace/manifest';
import { workflows } from '../features/workflows/manifest';
import { templates } from '../features/templates/manifest';

export const features = [
  identity,
  people,
  notify,
  delivery,
  groups,
  scim,
  chat,
  emoji,
  previews,
  files,
  memory,
  documents,
  datasets,
  connectors,
  assistant,
  integrations,
  invocations,
  // Google Workspace and the meeting tools lead the administration's
  // group "Integrations and audit", before the tools built in (GIF search,
  // dictation, malware scanning).
  meetings,
  google,
  gifs,
  dictation,
  scanning,
  shares,
  compliance,
  holds,
  encryption,
  workflows,
  templates,
  workspace,
  imports,
  drafts,
  scheduledmessages,
  reminders,
  search,
  audit,
] as const satisfies readonly FeatureManifest[];

installFeatures(features);
