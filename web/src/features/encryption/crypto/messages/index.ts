// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The messages of a channel on this device: opening one, those on their
// way, and the search over what it opened.
export { Opening, type Stored, inOrder, unopened } from './opening';
export { type Hit, search } from './search';
export { UnsentMessages } from './unsent';
