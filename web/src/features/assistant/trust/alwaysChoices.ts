// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Always, ConfirmationAsk } from './trustQueries';

/** One choice of "from now on" on a confirmation: what the person
 * allows besides this one call, with the words for it. */
export interface AlwaysChoice {
  key: string;
  always: Always;
  /** The i18n key of its label and the values it names. */
  label: string;
  values?: Record<string, string>;
}

type Destination = ConfirmationAsk['destinations'][number];

/** The destinations a rule can name; a reply's thread, an event and a
 * search are none. */
const named = (d: Destination) =>
  d.kind === 'mail' || d.kind === 'host' || d.kind === 'folder' || d.kind === 'file';

/** A destination's pattern for itself, or for its domain: every address
 * at it, a host and every name below it. */
function patternOf(d: Destination, domain: boolean): string {
  if (!domain || (d.kind !== 'mail' && d.kind !== 'host')) return `${d.kind}:${d.value}`;
  if (d.kind === 'mail') return `mail:@${d.value.split('@')[1] ?? ''}`;
  return `host:**.${d.value.replace(/^www\./, '')}`;
}

/** The choices of level target: the call's destinations themselves, and
 * by their domains when that names more. */
function targetChoices(ask: ConfirmationAsk): AlwaysChoice[] {
  const dests = ask.destinations.filter(named);
  const exact = new Set(dests.map((d) => patternOf(d, false)));
  const out: AlwaysChoice[] = [];
  for (const domain of [false, true]) {
    const targets = [...new Set(dests.map((d) => patternOf(d, domain)))];
    if (targets.length === 0 || (domain && targets.every((p) => exact.has(p)))) continue;
    out.push({
      key: domain ? 'domains' : 'targets',
      always: { level: 'target', targets },
      label: domain ? 'trust.choice.domains' : 'trust.choice.targets',
      values: { targets: targets.map((p) => p.slice(p.indexOf(':') + 1)).join(', ') },
    });
  }
  return out;
}

/** The choices the confirmation offers within the organization's caps
 * (ask.levels): this conversation; its destinations, each itself or by
 * its domain; the tool; every outbound tool. */
export function alwaysChoices(ask: ConfirmationAsk | undefined, tool: string): AlwaysChoice[] {
  if (!ask) return [];
  return ask.levels.flatMap((level): AlwaysChoice[] => {
    switch (level) {
      case 'target':
        return targetChoices(ask);
      case 'all':
        return [{ key: 'all', always: { level }, label: 'trust.choice.all' }];
      default:
        return [
          { key: level, always: { level }, label: `trust.choice.${level}`, values: { tool } },
        ];
    }
  });
}
