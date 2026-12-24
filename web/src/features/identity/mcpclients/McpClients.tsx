// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Badge,
  Button,
  Checkbox,
  ConfirmDialog,
  Panel,
  PanelActions,
  PanelLead,
  SecretReveal,
  Stack,
  TextArea,
  TextField,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { useCreating } from '../../../ui/lists/collection';
import { FormDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import './mcpClients.css';
import { type OAuthClient, useDeleteClient, useOAuthClients, useRegisterClient } from './queries';

type Created = components['schemas']['OAuthClientCreated'];

/** The MCP clients an admin registered in advance: their redirect hosts,
 * registering one (a recent sign-in, every admin is mailed) and deleting
 * one, which ends the grants it holds. */
export function McpClients() {
  const { t } = useTranslation();
  const clients = useOAuthClients();
  const creating = useCreating();
  return (
    <Panel title={t('identity.mcpClients.title')} heading={3}>
      <PanelActions>
        <Button variant="secondary" onClick={creating.start}>
          {t('identity.mcpClients.register')}
        </Button>
      </PanelActions>
      <PanelLead>{t('identity.mcpClients.intro')}</PanelLead>
      <ErrorText error={clients.error} />
      {clients.data?.length === 0 && (
        <p className="mcp-clients-note">{t('identity.mcpClients.none')}</p>
      )}
      {(clients.data?.length ?? 0) > 0 && (
        <ul className="mcp-clients-list">
          {clients.data?.map((c) => (
            <ClientRow key={c.id} client={c} />
          ))}
        </ul>
      )}
      {creating.opened && <RegisterDialog onClose={creating.close} />}
    </Panel>
  );
}

function ClientRow({ client: c }: { client: OAuthClient }) {
  const { t } = useTranslation();
  const remove = useDeleteClient();
  const [confirming, setConfirming] = useState(false);
  const hosts = [...new Set(c.redirectUris.map(hostOf))].join(', ');
  return (
    <li className="mcp-clients-row">
      <div>
        <p className="mcp-clients-name">
          {c.name}{' '}
          {c.confidential && <Badge tone="neutral">{t('identity.mcpClients.confidential')}</Badge>}
        </p>
        <p className="mcp-clients-note">{t('identity.mcpClients.returnsTo', { hosts })}</p>
        <p className="mcp-clients-note">
          {t('identity.mcpClients.clientId')} <code>{c.id}</code>
        </p>
        <ErrorText error={remove.error} />
      </div>
      <Button
        variant="ghost"
        onClick={() => {
          setConfirming(true);
        }}
      >
        {t('identity.mcpClients.delete')}
      </Button>
      <ConfirmDialog
        open={confirming}
        tone="danger"
        title={t('identity.mcpClients.deleteTitle', { name: c.name })}
        body={t('identity.mcpClients.deleteBody')}
        confirmLabel={t('identity.mcpClients.delete')}
        cancelLabel={t('identity.mcpClients.cancel')}
        busy={remove.isPending}
        onConfirm={() => {
          remove.mutate(c.id, {
            onSettled: () => {
              setConfirming(false);
            },
          });
        }}
        onClose={() => {
          setConfirming(false);
        }}
      />
    </li>
  );
}

/** The host of a redirect URI, or the URI itself for a private-use
 * scheme, which has none. */
function hostOf(uri: string): string {
  try {
    return new URL(uri).host || uri;
  } catch {
    return uri;
  }
}

function RegisterDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const register = useRegisterClient();
  const [name, setName] = useState('');
  const [uris, setUris] = useState('');
  const [confidential, setConfidential] = useState(false);
  const [created, setCreated] = useState<Created>();
  const redirectUris = uris.split(/\s+/).filter(Boolean);
  return (
    <FormDialog
      eyebrow={t('identity.mcpClients.title')}
      title={created ? created.client.name : t('identity.mcpClients.register')}
      lede={created ? undefined : t('identity.mcpClients.registerIntro')}
      done={
        created && (
          <Stack gap={12}>
            <p>
              {t('identity.mcpClients.clientId')} <code>{created.client.id}</code>
            </p>
            {created.clientSecret && (
              <SecretReveal
                title={t('identity.mcpClients.created', { name: created.client.name })}
                body={t('identity.mcpClients.createdBody')}
                label={t('identity.mcpClients.secret')}
                value={created.clientSecret}
                copyLabel={t('identity.copy')}
                copiedLabel={t('identity.copied')}
                failedLabel={t('ui.copyFailed')}
              />
            )}
          </Stack>
        )
      }
      submitLabel={t('identity.mcpClients.registerSubmit')}
      pending={register.isPending}
      canSubmit={name.trim() !== '' && redirectUris.length > 0}
      onClose={onClose}
      onSubmit={() => {
        register.mutate(
          { name: name.trim(), redirectUris, ...(confidential ? { confidential } : {}) },
          { onSuccess: setCreated },
        );
      }}
    >
      <TextField
        id={`${id}-name`}
        label={t('identity.mcpClients.name')}
        value={name}
        required
        maxLength={100}
        onChange={(event) => {
          setName(event.target.value);
        }}
      />
      <TextArea
        id={`${id}-uris`}
        label={t('identity.mcpClients.redirectUris')}
        hint={t('identity.mcpClients.redirectUrisHint')}
        value={uris}
        rows={3}
        required
        onChange={(event) => {
          setUris(event.target.value);
        }}
      />
      <Checkbox
        id={`${id}-confidential`}
        label={t('identity.mcpClients.confidential')}
        description={t('identity.mcpClients.confidentialHint')}
        checked={confidential}
        onChange={(event) => {
          setConfidential(event.target.checked);
        }}
      />
      <ErrorText error={register.error} />
    </FormDialog>
  );
}
