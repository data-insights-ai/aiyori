// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup, Disclosure, DisclosureMeta, Select } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { useScopes } from './keyQueries';
import './keys.css';
import { type Area, areasOf, useScopeWords } from './scopeNames';

type Scope = components['schemas']['ApiKeyScope'];
type Role = components['schemas']['Role'];
type Level = 'none' | 'read' | 'write';

const groups = ['conversations', 'integrations', 'administration'] as const;

/** Approving an assistant's calls with a key lets the agent that holds
 * it approve what it asked for itself (docs/explanation/trust-rules.md): the person grants it
 * knowingly, with a warning the choice names as its description, and no
 * starting point includes it. */
const knowingly = 'assistant-confirmation:write';

/**
 * What a key may do, as the server lists it (`listApiKeyScopes`, which
 * derives the groups from the contract's tags): only the scopes the
 * owner's `role` may carry, one control per area (no access, read, read
 * and change; change only where the area has something to change), the
 * areas under their group's heading, an admin's admin rights one row per
 * area under Administration, a group of more than four folded
 * with what it grants as its summary, and a starting point on top.
 */
export function ScopeChoice({
  chosen,
  onChange,
  role,
}: {
  chosen: string[];
  onChange: (scopes: string[]) => void;
  role: Role;
}) {
  const { t } = useTranslation();
  const offered = useScopes().data?.filter((s) => s.roles.includes(role)) ?? [];
  return (
    <fieldset className="scope-choice">
      <legend>{t('identity.keys.scopes')}</legend>
      <Presets offered={offered} chosen={chosen} onChange={onChange} />
      {groups.map((group) => {
        const areas = areasOf(offered.filter((s) => s.group === group));
        return (
          areas.length > 0 && (
            <ScopeGroup
              key={group}
              group={group}
              areas={areas}
              chosen={chosen}
              onChange={onChange}
            />
          )
        );
      })}
    </fieldset>
  );
}

/** One area's control: its read scope, and with change its write scope
 * too; note is a plain line under it, such as what is granted already. */
export function AreaChoice({
  area,
  chosen,
  onChange,
  note = '',
}: {
  area: Area;
  chosen: string[];
  onChange: (scopes: string[]) => void;
  note?: string;
}) {
  const { t } = useTranslation();
  const words = useScopeWords();
  const name = useId();
  const own = [area.read, area.write].filter((s) => s !== undefined);
  const level: Level =
    area.write && chosen.includes(area.write)
      ? 'write'
      : area.read && chosen.includes(area.read)
        ? 'read'
        : 'none';
  const levels: Level[] = [
    'none',
    ...(area.read ? ['read' as const] : []),
    ...(area.write ? ['write' as const] : []),
  ];
  const word = (l: Level) => words.level(l, area.read !== undefined);
  const warn = area.write === knowingly;
  return (
    <ChoiceGroup
      legend={words.area(area)}
      name={name}
      appearance="segments"
      options={levels.map((l) => ({ value: l, label: word(l) }))}
      value={level}
      onChange={(next: string) => {
        const rest = chosen.filter((s) => !own.includes(s));
        const add = next === 'write' ? own : next === 'read' && area.read ? [area.read] : [];
        onChange([...rest, ...add]);
      }}
      hint={warn ? t('identity.keys.scope.knowingly') : note}
      hintTone={warn ? 'warn' : 'neutral'}
    />
  );
}

/** One group: a heading, folded when it has more than four areas, and
 * how many of them the key reaches. */
function ScopeGroup({
  group,
  areas,
  chosen,
  onChange,
}: {
  group: string;
  areas: Area[];
  chosen: string[];
  onChange: (scopes: string[]) => void;
}) {
  const { t } = useTranslation();
  const granted = areas.filter((a) =>
    [a.read, a.write].some((s) => s && chosen.includes(s)),
  ).length;
  return (
    <Disclosure
      title={t(`identity.keys.scope.groups.${group}`)}
      headingLevel={3}
      defaultOpen={areas.length <= 4}
      className="scope-group"
    >
      <DisclosureMeta>
        {t('identity.keys.scope.meta', { count: areas.length, granted })}
      </DisclosureMeta>
      {areas.map((area) => (
        <AreaChoice key={area.name} area={area} chosen={chosen} onChange={onChange} />
      ))}
    </Disclosure>
  );
}

/** The starting point: reading or acting in one's conversations, or
 * everything the role may but approving an assistant's calls
 * (knowingly). It sets the areas, which stay editable; once one
 * changes, it reads "Custom". */
function Presets({
  offered,
  chosen,
  onChange,
}: {
  offered: Scope[];
  chosen: string[];
  onChange: (scopes: string[]) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const talk = offered.filter((s) => s.group === 'conversations');
  const presets: Record<string, string[]> = {
    read: talk.filter((s) => s.level === 'read').map((s) => s.scope),
    act: talk.map((s) => s.scope),
    all: offered.map((s) => s.scope).filter((s) => s !== knowingly),
  };
  const same = (a: string[], b: string[]) => a.length === b.length && a.every((s) => b.includes(s));
  const now =
    Object.keys(presets).find((key) => chosen.length > 0 && same(presets[key] ?? [], chosen)) ??
    'custom';
  return (
    <Select
      id={`${id}-start`}
      label={t('identity.keys.scope.presets.label')}
      mono={false}
      value={now}
      onChange={(event) => {
        const scopes = presets[event.target.value];
        if (scopes) onChange(scopes);
      }}
    >
      {['custom', 'read', 'act', 'all'].map((key) => (
        <option key={key} value={key}>
          {t(`identity.keys.scope.presets.${key}`)}
        </option>
      ))}
    </Select>
  );
}
