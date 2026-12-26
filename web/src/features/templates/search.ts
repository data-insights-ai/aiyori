// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What the address of Settings → AI → Templates says: `from` is the agent
// to save as a template, which its record links to.

export interface TemplatesSearch {
  from?: string | undefined;
}

export const templatesSearch = (s: Record<string, unknown>): TemplatesSearch =>
  typeof s.from === 'string' ? { from: s.from } : {};
