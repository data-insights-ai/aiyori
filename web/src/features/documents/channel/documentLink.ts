// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
/** Where a document opens. */
export const documentLink = (d: { id: string; channelId: string }) => ({
  to: '/channels/$channelId/documents/$documentId' as const,
  params: { channelId: d.channelId, documentId: d.id },
});
