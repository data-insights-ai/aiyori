// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type LiveBlockParams, slot } from '../../slots';

/** The kind and parameters of a live block's address in Markdown, which the
 * server writes (liveLink in internal/modules/documents/internal/engine). The
 * address holds text alone, so what reads as a number or a switch is one
 * where the kind's parameters are accepted that way. */
export function liveBlockAt(address: string): { kind: string; params: LiveBlockParams } {
  const [path = '', query = ''] = address.slice('aiyori:live/'.length).split('?', 2);
  const kind = decodeURIComponent(path);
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

const textOrValue = (text: string) =>
  /^(true|false|\d{1,9})$/.test(text) ? [text, JSON.parse(text) as unknown] : [text];
