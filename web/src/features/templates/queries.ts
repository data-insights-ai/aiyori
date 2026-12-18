// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The templates' query keys; the gallery's queries build on them.

export const templateKeys = {
  all: ['templates'] as const,
  /** The applied templates: their list and each one. */
  applied: ['templates', 'applied'] as const,
  appliedOne: (id: string) => ['templates', 'applied', id] as const,
};
