// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Following the positions of the caller's conversations and followed
// threads (ADR 0032): the lists refetch by id what moved, not as a whole.
export { followPositions, moved, positionsKey, positionsOf, threadPositionsKey } from './following';
export type { Named } from './following';
