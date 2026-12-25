// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { renderHook } from '@testing-library/react';

import { createQueryClient } from '../../app/queryClient';
import { recordRequests } from '../../test/requests';
import { useCreateDataSet, useUpdateDataSet } from '../datasets/queries';
import { useComment } from '../documents/comments/queries';
import { useCreateDocument, useRenameDocument } from '../documents/queries';
import { meQuery } from '../identity';
import { resetIdentityMock } from '../identity/mocks/identity';
import { useSaveEntry } from '../memory/queries';
import { slot } from '../slots';
import { type Parameter, useApply } from '../templates/queries';
import { useSaveWorkflow, useValidation, type WorkflowRequest } from '../workflows/editor/queries';
import type { Workflow } from '../workflows/queries';
import { useStartRun } from '../workflows/record/actions';
import { engineering } from './testing';

const id = crypto.randomUUID();
const document = { id, channelId: engineering };
const entry = { id, change: { text: 'a secret' } };
const workflow: WorkflowRequest = {
  scope: 'channel',
  channelId: engineering,
  name: 'a secret',
  definition: {
    trigger: { kind: 'command' },
    steps: [],
  },
};
const stored = { id, version: 1, ...workflow } as unknown as Workflow;
const rooms: Parameter[] = [
  { name: 'room', type: 'channel', example: '' },
  { name: 'rooms', type: 'channels', example: [] },
];
const application = (values: Record<string, unknown>) => ({
  templateId: 'standup',
  values: { room: '', rooms: [], ...values },
  agent: { agentId: id },
});

const writes: Record<string, () => () => Promise<unknown>> = {
  'an entry of the record': function useWrite() {
    const save = useSaveEntry(engineering);
    return () => save.mutateAsync({ ...entry, confirm: false });
  },
  'an entry confirmed': function useWrite() {
    const save = useSaveEntry(engineering);
    return () => save.mutateAsync({ ...entry, confirm: true });
  },
  'a data set': function useWrite() {
    const create = useCreateDataSet(engineering);
    return () => create.mutateAsync({ name: 'a secret', columns: [{ name: 'n', type: 'number' }] });
  },
  'a data set’s new name': function useWrite() {
    const update = useUpdateDataSet(document);
    return () => update.mutateAsync({ version: 1, name: 'a secret' });
  },
  'a document': function useWrite() {
    const create = useCreateDocument(engineering);
    return () => create.mutateAsync('a secret');
  },
  'a document’s new title': function useWrite() {
    const rename = useRenameDocument(document);
    return () => rename.mutateAsync('a secret');
  },
  'a comment on a document': function useWrite() {
    const comment = useComment(document, undefined);
    return () =>
      comment.mutateAsync({ markdown: 'a secret', version: 1, range: { from: 1, to: 2 } });
  },
  'a workflow': function useWrite() {
    const save = useSaveWorkflow(undefined, () => {});
    return () => save.mutateAsync(workflow);
  },
  'a workflow’s new version': function useWrite() {
    const save = useSaveWorkflow(stored, () => {});
    return () => save.mutateAsync(workflow);
  },
  'a workflow being written': function useWrite() {
    const validation = useValidation(workflow);
    return () => validation.refetch({ throwOnError: true });
  },
  'what a workflow starts with': function useWrite() {
    const start = useStartRun(stored);
    return () => start.mutateAsync('a secret');
  },
  'a template for a channel': function useWrite() {
    const apply = useApply(rooms);
    return () => apply.mutateAsync(application({ room: engineering }));
  },
  'a template for several channels': function useWrite() {
    const apply = useApply(rooms);
    return () => apply.mutateAsync(application({ rooms: [engineering] }));
  },
};

// What people write into a channel is the channel's text: a server that
// calls an encrypted channel plain later gets none of it (ADR 0006).
test.each(Object.entries(writes))(
  '%s is not sent to a channel marked encrypted here, though the server calls it plain',
  async (_, useWrite) => {
    resetIdentityMock(true);
    const client = createQueryClient();
    const me = await client.query(meQuery);
    if (!me) throw new Error('not signed in');
    // #engineering of the chat mock, which the server calls plain.
    await slot('sealing')[0]?.markSealed(me.id, engineering);
    const { asked, stop } = recordRequests(['POST', 'PATCH', 'PUT']);
    const { result } = renderHook(useWrite, {
      wrapper: (props) => <QueryClientProvider client={client} {...props} />,
    });
    await expect(result.current()).rejects.toThrow('without end-to-end encryption');
    expect(asked).toEqual([]);
    stop();
  },
);
