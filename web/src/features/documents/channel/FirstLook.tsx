// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useSearch } from '@tanstack/react-router';
import { useEffect, useState } from 'react';

import type { Channel } from '../../chat';
import { hasChannelDocument, useChannelDocument } from './channelDocument';
import { documentLink } from './documentLink';

/** The channels whose document a new member was led to since the app
 * loaded: going back to the channel shows the channel, also before its
 * messages are marked read. */
const led = new WeakMap<QueryClient, Set<string>>();

/** Leads a new member to the channel's document on their first look at the
 * channel, not when they followed a link to a message; a channel without
 * one shows its messages. */
export function FirstLook({ channel }: { channel: Channel }) {
  return <Look key={channel.id} channel={channel} />;
}

function Look({ channel }: { channel: Channel }) {
  const client = useQueryClient();
  const navigate = useNavigate();
  const { message, thread }: { message?: unknown; thread?: unknown } = useSearch({ strict: false });
  // As it was when the channel opened: showing its messages reads them.
  const [first] = useState(
    () =>
      channel.firstLook === true &&
      hasChannelDocument(channel) &&
      message === undefined &&
      thread === undefined &&
      led.get(client)?.has(channel.id) !== true,
  );
  const { data: document } = useChannelDocument(channel.id, first);
  useEffect(() => {
    if (!first || !document || led.get(client)?.has(channel.id)) return;
    led.set(client, (led.get(client) ?? new Set()).add(channel.id));
    void navigate(documentLink(document));
  }, [first, document, client, channel.id, navigate]);
  return null;
}
