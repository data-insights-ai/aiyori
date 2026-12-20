// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Where the workflow builder opens (ADR 0037, "Authoring": a page of its
// own, never the channel's side panel): a workflow by its id, or a new
// one of a channel or, without one, of the workspace. `from` says the
// admins' overview opened it, which its way back leads to.

export interface BuilderSearch {
  from?: 'admin' | undefined;
}

export const builderSearch = (s: Record<string, unknown>): BuilderSearch =>
  s.from === 'admin' ? { from: 'admin' } : {};

export interface NewWorkflowSearch {
  channel?: string | undefined;
  from?: 'admin' | undefined;
}

export const newWorkflowSearch = (s: Record<string, unknown>): NewWorkflowSearch => ({
  ...(typeof s.channel === 'string' ? { channel: s.channel } : {}),
  ...builderSearch(s),
});

/** The builder of a workflow. */
export const builderLink = (workflowId: string, from?: 'admin') => ({
  to: '/workflows/$workflowId' as const,
  params: { workflowId },
  search: from ? { from } : {},
});

/** The builder of a new workflow of a channel, or of the workspace. */
export const newWorkflowLink = (channelId: string | undefined) => ({
  to: '/workflows/new' as const,
  search: channelId === undefined ? { from: 'admin' as const } : { channel: channelId },
});
