// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';

import { seededLarge } from '../../../mocks/scale';

type User = components['schemas']['User'];

const first = [
  'Amara',
  'Bruno',
  'Chen',
  'Dalia',
  'Emil',
  'Fatima',
  'Gustav',
  'Hana',
  'Ivo',
  'Jonas',
  'Keiko',
  'Lena',
  'Mateo',
  'Nora',
  'Omar',
];
const last = [
  'Berger',
  'Costa',
  'Novak',
  'Okafor',
  'Petrov',
  'Quist',
  'Romero',
  'Sato',
  'Tanaka',
  'Weber',
];

// The large seed (scale.ts) adds these, for 450 colleagues.
const moreLast = [
  'Achterberg',
  'Bianchi',
  'Christensen',
  'Dimitrov',
  'Eriksson',
  'Fernández-Castellanos',
  'Grünwald',
  'Hoffmann-Schröder',
  'Ibrahim',
  'Jovanović',
  'Kowalczyk',
  'Lindqvist',
  'Maier',
  'Nakamura',
  'Oyelaran',
  'Papadopoulos',
  'Rasmussen',
  'Schwarzenberger',
  'Vasquez',
  'Zimmermann',
];

/** 150 more colleagues (450 seeded large), so the people picker shows how
 * it scales: every first name with every last name, addresses from both. */
export function generatedPeople(base: User): User[] {
  const lasts = seededLarge ? [...last, ...moreLast] : last;
  return first.flatMap((f, i) =>
    lasts.map((l, j) => {
      const n = 100 + i * lasts.length + j;
      return {
        ...base,
        id: `0193a5d0-0000-7000-8000-${n.toString().padStart(12, '0')}`,
        displayName: `${f} ${l}`,
        email: `${f}.${l}@example.org`.toLowerCase(),
        role: 'member' as const,
      };
    }),
  );
}

/** The directory search as the server answers it: the start of the name
 * or of a word of it, or the complete address, and for an admin also the
 * start of the address; names that start with it first. */
export function searchPeople<T extends User>(
  people: readonly T[],
  q: string,
  limit: number,
  admin: boolean,
): T[] {
  const p = q.trim().toLowerCase();
  const starts = (u: T) => u.displayName.toLowerCase().startsWith(p);
  const address = (u: T) =>
    u.email !== undefined && (admin ? u.email.startsWith(p) : u.email === p);
  return people
    .filter((u) => starts(u) || u.displayName.toLowerCase().includes(` ${p}`) || address(u))
    .sort(
      (a, b) => Number(starts(b)) - Number(starts(a)) || a.displayName.localeCompare(b.displayName),
    )
    .slice(0, limit);
}
