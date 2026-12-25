// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed document's entries: sealed, opened, and what this device keeps
// of the text.
export { Documents, type NewDocument, type OpenedEntry, type SealedEntry } from './documents';
export { type EntryHead, type EntryKind, maxOthers } from './entry';
export { DocumentTexts, type KeptSnapshot, type KeptText } from './texts';
