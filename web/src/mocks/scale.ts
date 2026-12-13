// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** Whether the mocks start seeded large (`VITE_MOCK_SCALE=large`): hundreds
 * of channels, people, messages and entries besides the demo, so a page
 * shows how it scales. The screenshot sweep (e2e/sweep) runs on it. */
export const seededLarge = import.meta.env.VITE_MOCK_SCALE === 'large';

const words = [
  'alpha',
  'analytics',
  'backend',
  'billing',
  'compliance',
  'datenschutz',
  'design',
  'devops',
  'finance',
  'frontend',
  'hiring',
  'infra',
  'kundenportal',
  'legal',
  'marketing',
  'mobile',
  'onboarding',
  'platform',
  'product',
  'research',
  'sales',
  'security',
  'support',
  'vertrieb',
];

/** The nth of a family of generated names, from a short list of words,
 * so that sorting and searching them reads naturally: `security-14`. */
export function generatedName(n: number): string {
  return `${words[n % words.length] ?? 'team'}-${String(Math.floor(n / words.length) + 1)}`;
}

/** Texts of every length, the longest a German compound that must wrap. */
export const sampleTexts = [
  'Short update.',
  'The numbers for this week are in the shared folder; please check yours before Friday.',
  'Abstimmung der Datenschutz-Folgenabschätzung für das Kundenportal und die Einwilligungsverwaltung',
  'Can someone review the pull request for the new retention rules? It touches the export, the audit log and the search index, so it needs two reviewers.',
  'Rechnungsprüfungsverfahrensbeschleunigungsvorschlag',
  'Done ✅',
];
