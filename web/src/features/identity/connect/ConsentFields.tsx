// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Loading, Select, TextField } from '@data-insights-ai/ui';
import { Suspense, useId } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { entryOf } from '../../../i18n/i18n';
import { ErrorText } from '../../../ui/ErrorText';
import { PartBoundary } from '../../../ui/PartBoundary';
import { slot } from '../../slots';
import { ChannelPicker } from '../../chat/channels';
import { useMe } from '..';
import { AreaChoice, areasOf, useScopes, useScopeWords } from '../keys';
import { useMyServiceAccounts } from '../serviceaccounts';

type OAuthRequest = components['schemas']['OAuthRequest'];
type User = components['schemas']['User'];

/** What the person chose on the consent page. */
export interface Draft {
  account: string;
  name: string;
  unticked: string[];
  channels: string[];
  /** The last day, as the date field holds it; empty for none. */
  expires: string;
  messageIsYes: boolean;
}

/** The account choice that creates a new service account. */
export const newAccount = 'new';

/** The scopes offered: those asked for, or, when the client named none,
 * the key dialog's "act in your conversations" starting point. */
export function useOffered(request: OAuthRequest): string[] {
  const all = useScopes().data ?? [];
  if (request.scopes.length > 0) return request.scopes;
  return all
    .filter((s) => s.group === 'conversations' && s.roles.includes('member'))
    .map((s) => s.scope);
}

/** The offered scopes the page shows, so the only ones it may send: all
 * of them once the list of scopes loaded (one it does not know on a row
 * of its own), none before or when it failed. Nothing goes unseen. */
export function useShown(offered: string[]): string[] {
  return useScopes().isSuccess ? offered : [];
}

/** The service account the tool acts as: one of the person's own, or a
 * new one named here. */
export function AccountField({
  id,
  account,
  name,
  onAccount,
  onName,
}: {
  id: string;
  account: string;
  name: string;
  onAccount: (account: string) => void;
  onName: (name: string) => void;
}) {
  const { t } = useTranslation();
  const accounts = (useMyServiceAccounts().data ?? []).filter((a) => !a.disabled);
  const chosen = accounts.find((a) => a.id === account);
  return (
    <>
      <Select
        id={`${id}-account`}
        label={t('identity.connect.account')}
        hint={t('identity.connect.accountHint')}
        value={account}
        onChange={(event) => {
          onAccount(event.target.value);
        }}
      >
        <option value={newAccount}>{t('identity.connect.newAccount')}</option>
        {accounts.map((a) => (
          <option key={a.id} value={a.id}>
            {a.displayName}
          </option>
        ))}
      </Select>
      {chosen && <AgentFacts account={chosen} />}
      {account === newAccount && (
        <TextField
          id={`${id}-name`}
          label={t('identity.connect.accountName')}
          value={name}
          required
          maxLength={100}
          onChange={(event) => {
            onName(event.target.value);
          }}
        />
      )}
    </>
  );
}

const runtimes = {
  external: 'identity.connect.runtime.external',
  none: 'identity.connect.runtime.none',
} as const;

/** The chosen account as an agent (ADR 0040): where its work runs, and
 * its owner's opt-in to being asked where it is no member (slot
 * agentOptIn), which a webhook then makes an outside agent. */
function AgentFacts({ account }: { account: User }) {
  const { t } = useTranslation();
  const runtime = entryOf(runtimes, account.runtime ?? 'none') ?? runtimes.none;
  return (
    <>
      <p className="hint">{t(runtime)}</p>
      {/* Its chunk may still load on a page opened straight from the
          tool: the form stays while it does. */}
      <Suspense fallback={null}>
        {slot('agentOptIn').map((Part, i) => (
          <PartBoundary key={i}>
            <Part account={account} set />
          </PartBoundary>
        ))}
      </Suspense>
    </>
  );
}

/** The scopes offered, one control per area as in the key dialog (no
 * access, read, read and change), each marked with what the grant holds;
 * one the list of scopes does not know as its id to untick; those never
 * granted this way named below. */
export function ScopesField({
  request,
  held,
  offered,
  chosen,
  onChange,
}: {
  request: OAuthRequest;
  /** What the chosen account's grant for this tool holds already. */
  held: string[];
  offered: string[];
  chosen: string[];
  onChange: (chosen: string[]) => void;
}) {
  const { t } = useTranslation();
  const words = useScopeWords();
  const id = useId();
  const list = useScopes();
  const shown = useShown(offered);
  const scopes = (list.data ?? []).filter((s) => shown.includes(s.scope));
  const unknown = shown.filter((o) => !scopes.some((s) => s.scope === o));
  const granted = new Set(held);
  const grantedLevel = (read?: string, write?: string) =>
    write && granted.has(write) ? 'write' : read && granted.has(read) ? 'read' : undefined;
  return (
    <fieldset className="scope-choice">
      <legend>{t('identity.connect.scopes')}</legend>
      {areasOf(scopes).map((area) => {
        const holds = grantedLevel(area.read, area.write);
        return (
          <AreaChoice
            key={`${area.name}-${String(area.admin)}`}
            area={area}
            chosen={chosen}
            onChange={onChange}
            note={
              holds
                ? t('identity.connect.already', {
                    level: words.level(holds, area.read !== undefined),
                  })
                : ''
            }
          />
        );
      })}
      {unknown.map((scope) => (
        <Checkbox
          key={scope}
          id={`${id}-${scope}`}
          label={scope}
          checked={chosen.includes(scope)}
          onChange={(event) => {
            onChange(event.target.checked ? [...chosen, scope] : chosen.filter((c) => c !== scope));
          }}
        />
      ))}
      {list.isPending && <Loading label={t('ui.loading')} />}
      <ErrorText error={list.error} />
      {(request.refused?.length ?? 0) > 0 && (
        <p className="connect-note">
          {t('identity.connect.notGranted', {
            scopes: request.refused?.map(words.scope).join(', '),
          })}
        </p>
      )}
    </fieldset>
  );
}

/** The limits besides the scopes: channels, the last day, and, while the
 * workspace lets tools read for their owner, whether the person's message
 * to the tool is their yes. */
export function LimitFields({
  id,
  draft,
  limits,
  ownerReading,
  change,
}: {
  id: string;
  draft: Draft;
  /** kept: the account's grant keeps its own channels and end; new: a
   * new account reads no channel yet, so only the end is chosen. */
  limits: 'chosen' | 'new' | 'kept';
  ownerReading: boolean;
  change: (next: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  const me = useMe();
  return (
    <>
      {limits === 'kept' ? (
        <p className="connect-note">{t('identity.connect.keepsLimits')}</p>
      ) : (
        <>
          {limits === 'new' ? (
            <p className="connect-note">{t('identity.connect.newAccountChannels')}</p>
          ) : (
            <ChannelPicker
              id={`${id}-channels`}
              label={t('identity.keys.channels')}
              hint={t('identity.keys.channelsHint')}
              me={me.data?.id ?? ''}
              values={draft.channels}
              onChange={(channels) => {
                change({ channels });
              }}
            />
          )}
          <TextField
            id={`${id}-expires`}
            type="date"
            label={t('identity.keys.expires')}
            hint={t('identity.keys.expiresHint')}
            value={draft.expires}
            onChange={(event) => {
              change({ expires: event.target.value });
            }}
          />
        </>
      )}
      {ownerReading && (
        <Checkbox
          id={`${id}-message-is-yes`}
          label={t('identity.connect.messageIsYes')}
          description={t('identity.connect.messageIsYesHint')}
          checked={draft.messageIsYes}
          onChange={(event) => {
            change({ messageIsYes: event.target.checked });
          }}
        />
      )}
    </>
  );
}
