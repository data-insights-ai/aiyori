// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { useScopes } from './keyQueries';

type Scope = components['schemas']['ApiKeyScope'];

/** An area of the API (a tag) with its read and write scopes; in the
 * administration group an area's admin scopes (`<tag>:admin-read`,
 * `<tag>:admin-write`), so the same tag shows there once more. */
export interface Area {
  name: string;
  admin: boolean;
  read?: string;
  write?: string;
}

/** The scopes by area, in the server's order. */
export function areasOf(scopes: Scope[]): Area[] {
  const areas: Area[] = [];
  for (const s of scopes) {
    let area = areas.find((a) => a.name === s.area && a.admin === s.scope.includes(':admin-'));
    if (!area) {
      area = { name: s.area, admin: s.scope.includes(':admin-') };
      areas.push(area);
    }
    area[s.level] = s.scope;
  }
  return areas;
}

/** The words for an area and its levels in the reader's language, and a
 * scope's name built from them ("Chat: Read"), so no page shows a raw
 * scope id or the contract's English description. */
export function useScopeWords() {
  const { t } = useTranslation();
  const scopes = useScopes().data ?? [];
  const area = (a: Pick<Area, 'name' | 'admin'>) => {
    const label = t(`identity.keys.scope.areas.${a.name}`, a.name);
    return a.admin ? t('identity.keys.scope.asAdmin', { area: label }) : label;
  };
  // Change alone, where the area has nothing to read, does not claim reading.
  const level = (l: 'none' | 'read' | 'write', canRead: boolean) =>
    t(`identity.keys.scope.levels.${l === 'write' && !canRead ? 'change' : l}`);
  /** A scope's name; one the server does not list keeps its id. */
  const scope = (id: string) => {
    const s = scopes.find((x) => x.scope === id);
    if (!s) return id;
    const own = { name: s.area, admin: s.scope.includes(':admin-') };
    const canRead =
      s.level === 'read' ||
      scopes.some((x) => x.area === s.area && x.level === 'read' && x.group === s.group);
    return t('identity.keys.scope.named', { area: area(own), level: level(s.level, canRead) });
  };
  return { area, level, scope };
}
