// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** How many invitations the parts hold: one that names several channels
 * is kept at each of them. */
export function invitationCount(parts: { invitationIds?: string[] }[]): number {
  return new Set(parts.flatMap((p) => p.invitationIds ?? [])).size;
}
