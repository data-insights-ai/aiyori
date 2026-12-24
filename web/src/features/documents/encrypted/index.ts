// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Documents of end-to-end encrypted conversations in the page: the text as
// this device opened it, and what it sends sealed.
export { draftOf, sealedText, takeDraft } from './drafts';
export { GoneWatch } from './GoneWatch';
export { forgetSealed, type OpenDocument, type OpenState } from './openDocument';
export { emptyText, useCreateSealed } from './useCreateSealed';
export { titleOf, useKnownSealed, useOpenDocument } from './useOpenDocument';
export { useSealedChange } from './useSealedChange';
