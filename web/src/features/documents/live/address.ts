// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type LiveBlockParams, slot } from '../../slots';

const start = 'aiyori:live/';

/** The kind and parameters of a live block's address in Markdown, which the
 * server writes (liveLink in internal/modules/documents/internal/engine),
 * undefined for what the server reads as no live block. The address holds
 * text alone, so what reads as a number or a switch is one where the kind's
 * parameters are accepted that way. */
export function liveBlockAt(
  address: string,
): { kind: string; params: LiveBlockParams } | undefined {
  if (!address.startsWith(start)) return undefined;
  const [, path = '', query = ''] = /^([^?]*)\??(.*)$/s.exec(address.slice(start.length)) ?? [];
  if (/%(?![0-9a-f]{2})/i.test(path + query) || query.includes(';')) return undefined;
  const kind = decoded(path);
  if (kind === undefined) return undefined;
  const given = new URLSearchParams(query);
  let read: LiveBlockParams[] = [{}];
  for (const name of new Set(given.keys())) {
    const texts = given.getAll(name);
    const readings: unknown[] = texts.length > 1 ? [texts] : textOrValue(texts[0] ?? '');
    read = readings.flatMap((value) => read.map((p) => ({ ...p, [name]: value }))).slice(0, 64);
  }
  const accepted = read.find((p) =>
    slot('liveBlocks').some((b) => b.kind === kind && b.accepts(p)),
  );
  return { kind, params: accepted ?? read[0] ?? {} };
}

function decoded(text: string) {
  try {
    return decodeURIComponent(text);
  } catch {
    return undefined; // Bytes that are no text.
  }
}

const textOrValue = (text: string) =>
  /^(true|false|0|[1-9]\d{0,8})$/.test(text) ? [text, JSON.parse(text) as unknown] : [text];
