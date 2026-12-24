// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQueries } from '@tanstack/react-query';

import { api, everyPage } from '../../../api/client';
import { fail } from '../../../api/problem';
import { useMyChannels } from '../../chat';
import { type EngineOps, useEncryptionStatus, useEngine } from '../../encryption';
import { documentKeys } from '../queries';
import { forgetSealed } from './openDocument';

async function listed(channelId: string): Promise<Set<string>> {
  const all = await everyPage(async (cursor) => {
    const { data, error, response } = await api.GET('/channels/{channelId}/documents', {
      params: { path: { channelId }, query: { limit: 200, ...cursor } },
    });
    if (error) fail(error, response);
    return data;
  });
  return new Set(all.map((d) => d.id));
}

/** Erases what this device keeps of a conversation's documents that the
 * server says are gone. */
async function forgetGone(engine: EngineOps, channelId: string) {
  const kept = await engine.keptDocuments(channelId);
  if (kept.length === 0) return null;
  const there = await listed(channelId);
  for (const id of kept) {
    if (there.has(id)) continue;
    const { response } = await api.GET('/channel-documents/{documentId}', {
      params: { path: { documentId: id } },
    });
    if (response.status === 404) forgetSealed(engine, { channelId, id });
  }
  return null;
}

/** Kept mounted by the signed-in frame, as a document may be deleted while
 * nothing shows it, or while this device was away, and come back from the
 * key backup: a device that has any of an encrypted conversation asks for
 * them as the page starts, as the conversation is opened, and when one is
 * deleted. Of a conversation the person left it keeps what it has, as it
 * does the messages. */
export function GoneWatch() {
  const encrypted = useMyChannels().data?.filter((c) => c.encrypted) ?? [];
  return encrypted.length > 0 ? <WithDevice channels={encrypted.map((c) => c.id)} /> : null;
}

function WithDevice({ channels }: { channels: string[] }) {
  const engine = useEngine();
  const ready = useEncryptionStatus().data?.device === true;
  return engine && ready ? <Watch engine={engine} channels={channels} /> : null;
}

function Watch({ engine, channels }: { engine: EngineOps; channels: string[] }) {
  useQueries({
    queries: channels.map((id) => ({
      queryKey: documentKeys.gone(id),
      queryFn: () => forgetGone(engine, id),
      staleTime: Number.POSITIVE_INFINITY,
      gcTime: 0,
    })),
  });
  return null;
}
