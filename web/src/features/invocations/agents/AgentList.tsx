// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  MetaLine,
  MetaLineItem,
  RecordDetail,
  RecordMark,
  RecordStatus,
  Stack,
  StatusPill,
  Toolbar,
} from '@data-insights-ai/ui';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { PartBoundary } from '../../../ui/PartBoundary';
import { Collection, RecordRow, useOpened } from '../../../ui/lists/collection';
import { AutoLoad, type Pages } from '../../../ui/lists/LoadMore';
import { ScopeTabs } from '../../../ui/lists/ScopeTabs';
import { useMe } from '../../identity';
import { useNames } from '../../people/directory';
import { Avatar } from '../../people/profile';
import { type AgentKind, type AgentPlace, slot } from '../../slots';
import { grantKey } from '../grants';
import { type Agent, invocationKeys, useAgents } from '../queries';
import { NewAgent } from './NewAgent';

type Scope = 'mine' | 'organization' | 'people';

const runtimeOrder: readonly AgentKind['runtime'][] = ['hosted', 'external'];

/** The scopes of each page: in the settings one's own agents, then the
 * organization's; in the administration the organization's, then the
 * people's. */
const scopesOf: Record<AgentPlace, readonly [Scope, Scope]> = {
  settings: ['mine', 'organization'],
  admin: ['organization', 'people'],
};

/** Where an agent is created on each page: one's own in the settings,
 * the organization's in the administration. */
const createdIn: Record<AgentPlace, Scope> = { settings: 'mine', admin: 'organization' };

/**
 * Every agent the person sees on an Agents page, whatever its runtime,
 * as listAgents gives them: each row names how it runs and what it reads
 * where it is no member, and opens its runtime's own dialog (slot
 * agentKinds); one "New agent" asks where a new one runs.
 */
export function AgentList({ place }: { place: AgentPlace }) {
  const agents = useAgents();
  const all = agents.data?.pages.flatMap((p) => p.items) ?? [];
  const me = useMe().data?.id;
  const queryClient = useQueryClient();
  const changed = () => queryClient.invalidateQueries({ queryKey: invocationKeys.agents });
  // Hosted agents first, as most agents are, then the outside ones.
  const kinds = [...slot('agentKinds')].sort(
    (a, b) => runtimeOrder.indexOf(a.runtime) - runtimeOrder.indexOf(b.runtime),
  );
  const inScope = (scope: Scope) => (a: Agent) =>
    scope === 'organization'
      ? a.ownerId === undefined
      : scope === 'mine'
        ? a.ownerId !== undefined && a.ownerId === me
        : a.ownerId !== undefined;
  return (
    <Stack gap={16}>
      {kinds.map(({ runtime, Lead }) =>
        Lead ? (
          <PartBoundary key={runtime}>
            <Lead place={place} />
          </PartBoundary>
        ) : null,
      )}
      <ScopeTabs scopes={scopesOf[place]}>
        {(scope) => (
          <Stack gap={16}>
            {scope === createdIn[place] && (
              <Toolbar>
                <NewAgent place={place} kinds={kinds} onCreated={() => void changed()} />
              </Toolbar>
            )}
            <Rows
              scope={scope}
              place={place}
              kinds={kinds}
              items={all.filter(inScope(scope))}
              list={agents}
              onChanged={() => void changed()}
            />
          </Stack>
        )}
      </ScopeTabs>
    </Stack>
  );
}

/** One scope's agents, each row opening its runtime's dialog. */
function Rows({
  scope,
  place,
  kinds,
  items,
  list,
  onChanged,
}: {
  scope: Scope;
  place: AgentPlace;
  kinds: readonly AgentKind[];
  items: Agent[];
  list: Pages & { error: Error | null; isPending: boolean; isSuccess: boolean };
  onChanged: () => void;
}) {
  const { t } = useTranslation();
  const opened = useOpened<string>();
  const open = items.find((a) => a.id === opened.opened);
  const Dialog = kinds.find((k) => k.runtime === open?.runtime)?.Dialog;
  return (
    <>
      <Collection
        title={t(`invocations.list.${scope}`)}
        note={t(`invocations.list.note.${scope}`)}
        pending={list.isPending}
        error={<ErrorText error={list.error} />}
        empty={
          // A scope's agents may follow on a later page.
          list.isSuccess &&
          !list.hasNextPage &&
          items.length === 0 && {
            title: t(`invocations.list.empty.${scope}`),
            body: t('invocations.list.emptyBody'),
          }
        }
      >
        {items.map((a) => (
          <AgentRow
            key={a.id}
            agent={a}
            owner={scope === 'people'}
            detail={kinds.find((k) => k.runtime === a.runtime)?.Detail}
            onOpen={() => {
              opened.open(a.id);
            }}
          />
        ))}
      </Collection>
      <AutoLoad list={list} />
      {open && Dialog && (
        <PartBoundary>
          <Dialog
            agentId={open.id}
            place={place}
            onClose={() => {
              opened.close();
              onChanged();
            }}
          />
        </PartBoundary>
      )}
    </>
  );
}

/** An agent's row: its initials, name, how it runs, what it reads where
 * it is no member (and an outside one's host), its owner among the people's, what its runtime adds, and
 * whether it is disabled. */
function AgentRow({
  agent: a,
  owner,
  detail: Detail,
  onOpen,
}: {
  agent: Agent;
  owner: boolean;
  detail: AgentKind['Detail'];
  onOpen: () => void;
}) {
  const { t } = useTranslation();
  const name = useNames();
  const facts = [
    t(`invocations.runtime.${a.runtime}`),
    a.host,
    a.grant
      ? t('invocations.list.reads', { grant: t(grantKey(a.grant)) })
      : t('invocations.list.membersOnly'),
    owner && a.ownerId ? name(a.ownerId) : undefined,
  ];
  return (
    <RecordRow title={a.displayName} onOpen={onOpen}>
      <RecordMark>
        {/* Every row has one, so the names line up: a hosted agent's own
            initials, any other agent's from its name; decoration, the
            name stands beside it. */}
        <Avatar name={a.displayName} initials={a.initials} />
      </RecordMark>
      <RecordDetail>
        <MetaLine>
          {facts.filter(Boolean).map((fact) => (
            <MetaLineItem key={fact}>{fact}</MetaLineItem>
          ))}
          {Detail && (
            <PartBoundary>
              <Detail agentId={a.id} />
            </PartBoundary>
          )}
        </MetaLine>
      </RecordDetail>
      {a.disabled && (
        <RecordStatus>
          <StatusPill tone="warn">{t('invocations.list.disabled')}</StatusPill>
        </RecordStatus>
      )}
    </RecordRow>
  );
}
