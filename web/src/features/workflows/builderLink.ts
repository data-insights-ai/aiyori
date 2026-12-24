// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Where the workflow builder opens (docs/explanation/workflows.md, "Authoring": a page of its
// own, never the channel's side panel): a workflow by its id, or a new
// one of a channel, of the caller's own (`own`) or, without either, of
// the workspace. `from` says the admins' overview opened it, which its
// way back leads to.

export interface BuilderSearch {
  from?: 'admin' | undefined;
}

export const builderSearch = (s: Record<string, unknown>): BuilderSearch =>
  s.from === 'admin' ? { from: 'admin' } : {};

export interface NewWorkflowSearch {
  channel?: string | undefined;
  own?: true | undefined;
  from?: 'admin' | undefined;
}

export const newWorkflowSearch = (s: Record<string, unknown>): NewWorkflowSearch => ({
  ...(typeof s.channel === 'string' ? { channel: s.channel } : {}),
  ...(s.own === true ? { own: true as const } : {}),
  ...builderSearch(s),
});

/** The builder of a workflow. */
export const builderLink = (workflowId: string, from?: 'admin') => ({
  to: '/workflows/$workflowId' as const,
  params: { workflowId },
  search: from ? { from } : {},
});

/** The builder of a new workflow of a channel, of the caller's own, or
 * of the workspace. */
export const newWorkflowLink = (channelId: string | undefined, own = false) => ({
  to: '/workflows/new' as const,
  search: own
    ? { own: true as const }
    : channelId === undefined
      ? { from: 'admin' as const }
      : { channel: channelId },
});

/** The list a channel's or a person's own workflow is on, with its
 * record open unless `open` says not. */
export const recordLink = (w: { id: string; channelId?: string | undefined }, open = true) => {
  const search = open ? { workflow: w.id } : {};
  return w.channelId === undefined
    ? { to: '/settings/workflows' as const, search }
    : {
        to: '/channels/$channelId/details/$tab' as const,
        params: { channelId: w.channelId, tab: 'workflows' },
        search,
      };
};
