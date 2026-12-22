// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  CopyValue,
  Fact,
  FactList,
  RecordDetail,
  RecordStatus,
  Stack,
  StatusPill,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { useTimeZone } from '../../people';
import { zoned } from '../../../ui/when';

import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { FormDialog, SideDialog } from '../../../ui/page/dialogs';
import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { bodyOf, fieldsOf, KindChoice, ProviderFields } from './ProviderFields';
import { RemoveProvider } from './RemoveProvider';
import {
  type SignOnProvider,
  useCreateProvider,
  useSignOnProviders,
  useSignOnRules,
  useUpdateProvider,
} from './signOnQueries';
import { SignOnRulesSections } from './SignOnRules';

/** /admin/sign-on: the providers (Google Workspace, Entra ID, other
 * OpenID Connect), a collection, and the rules of single sign-on with
 * the emergency accounts. */
export function SignOnAdminPage() {
  const rules = useSignOnRules();
  return (
    <Stack gap={32}>
      <SignOnProviders />
      <ErrorText error={rules.error} />
      {rules.data && <SignOnRulesSections rules={rules.data} />}
    </Stack>
  );
}

function SignOnProviders() {
  const { t } = useTranslation();
  const providers = useSignOnProviders();
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = providers.data?.find((p) => p.id === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={providers.error} />}
        title={t('identity.signOn.admin.title')}
        note={t('identity.signOn.admin.intro')}
        newLabel={t('identity.signOn.admin.add')}
        onNew={creating.start}
        pending={providers.isPending}
        empty={
          providers.data?.length === 0 && {
            title: t('identity.signOn.admin.none'),
            body: t('identity.signOn.admin.noneBody'),
          }
        }
      >
        {providers.data?.map((p) => (
          <RecordRow
            key={p.id}
            title={p.name}
            onOpen={() => {
              opened.open(p.id);
            }}
          >
            <RecordDetail>{p.issuer}</RecordDetail>
            <RecordStatus>
              <StatusPill tone={p.hasSecret ? 'ok' : 'neutral'}>
                {t(
                  p.hasSecret ? 'identity.signOn.admin.hasSecret' : 'identity.signOn.admin.public',
                )}
              </StatusPill>
            </RecordStatus>
          </RecordRow>
        ))}
      </Collection>
      {open && <ProviderDialog provider={open} onClose={opened.close} />}
      {creating.opened && (
        <NewProvider
          onClose={creating.close}
          onCreated={(p) => {
            creating.close();
            opened.open(p.id);
          }}
        />
      )}
    </Stack>
  );
}

/** Adds a provider of a kind, with only that kind's fields; the new
 * provider opens with the URLs to register at it. */
function NewProvider({
  onClose,
  onCreated,
}: {
  onClose: () => void;
  onCreated: (provider: SignOnProvider) => void;
}) {
  const { t } = useTranslation();
  const create = useCreateProvider();
  const [fields, setFields] = useState(fieldsOf());
  return (
    <FormDialog
      eyebrow={t('identity.signOn.admin.title')}
      title={t('identity.signOn.admin.add')}
      submitLabel={t('identity.signOn.admin.save')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        create.mutate(bodyOf(fields), { onSuccess: onCreated });
      }}
    >
      <KindChoice
        kind={fields.kind}
        onChange={(kind) => {
          setFields({ ...fields, kind });
        }}
      />
      <ProviderFields fields={fields} onChange={setFields} existing={false} />
      <ErrorText
        error={create.error}
        invalid={t('identity.signOn.admin.invalid')}
        conflict={t('identity.signOn.admin.conflict')}
      />
    </FormDialog>
  );
}

/** One provider, opened from its row: the URLs to register at it, its
 * settings, changed with Edit, and removing it after a confirmation. */
function ProviderDialog({ provider, onClose }: { provider: SignOnProvider; onClose: () => void }) {
  const { t } = useTranslation();
  const update = useUpdateProvider();
  const [fields, setFields] = useState(fieldsOf(provider));
  return (
    <SideDialog
      eyebrow={t('identity.signOn.admin.title')}
      title={provider.name}
      lede={provider.issuer}
      onClose={onClose}
    >
      <Stack gap={24}>
        <RegisterURLs provider={provider} />
        <SettingsSection
          title={t('identity.signOn.admin.settings')}
          saveLabel={t('identity.signOn.admin.save')}
          facts={
            <FactList layout="stacked">
              <Fact label={t('identity.signOn.admin.kind')}>
                {t(`identity.signOn.admin.kinds.${provider.kind}.label`)}
              </Fact>
              <Fact label={t('identity.signOn.admin.name')}>{provider.name}</Fact>
              <Fact label={t('identity.signOn.admin.issuer')} mono>
                {provider.issuer}
              </Fact>
              {provider.tenantId && (
                <Fact label={t('identity.signOn.admin.tenantId')} mono>
                  {provider.tenantId}
                </Fact>
              )}
              <Fact label={t('identity.signOn.admin.domains')}>
                {provider.signUpDomains.join(', ') || '—'}
              </Fact>
              {provider.saml ? (
                <SamlFacts saml={provider.saml} />
              ) : (
                <>
                  <Fact label={t('identity.signOn.admin.clientId')} mono>
                    {provider.clientId}
                  </Fact>
                  <Fact label={t('identity.signOn.admin.clientSecret')}>
                    {t(
                      provider.hasSecret
                        ? 'identity.signOn.admin.hasSecret'
                        : 'identity.signOn.admin.public',
                    )}
                  </Fact>
                </>
              )}
            </FactList>
          }
          onEdit={() => {
            setFields(fieldsOf(provider));
            update.reset();
          }}
          onSave={(done) => {
            update.mutate(
              { providerId: provider.id, change: bodyOf(fields, provider) },
              { onSuccess: done },
            );
          }}
          saving={update.isPending}
        >
          <ProviderFields fields={fields} onChange={setFields} existing />
          <ErrorText
            error={update.error}
            invalid={t('identity.signOn.admin.invalid')}
            conflict={t('identity.signOn.admin.conflict')}
          />
        </SettingsSection>
        <RemoveProvider provider={provider} onRemoved={onClose} />
      </Stack>
    </SideDialog>
  );
}

/** What a SAML provider's metadata said, and where it comes from. */
function SamlFacts({ saml }: { saml: NonNullable<SignOnProvider['saml']> }) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const date = new Intl.DateTimeFormat(regional(i18n.language), {
    ...zoned(zone),
    dateStyle: 'medium',
  });
  const verifies = (
    <Fact label={t('identity.signOn.admin.verifiesAddresses')}>
      {t(saml.verifiesAddresses ? 'identity.signOn.admin.yes' : 'identity.signOn.admin.no')}
    </Fact>
  );
  if (!saml.enabled) {
    return (
      <>
        <Fact label={t('identity.signOn.admin.ssoUrl')}>
          {t('identity.signOn.admin.samlWaiting')}
        </Fact>
        {verifies}
      </>
    );
  }
  return (
    <>
      <Fact label={t('identity.signOn.admin.ssoUrl')} mono>
        {saml.ssoUrl}
      </Fact>
      <Fact label={t('identity.signOn.admin.metadataUrl')} mono>
        {saml.idpMetadataUrl ?? t('identity.signOn.admin.metadataPasted')}
      </Fact>
      <Fact label={t('identity.signOn.admin.certificatesExpire')}>
        {saml.certificatesExpire.map((at) => date.format(new Date(at))).join(', ')}
      </Fact>
      {verifies}
    </>
  );
}

/** The URLs to copy into the provider's console: the redirect URL, for
 * another OpenID Connect provider the back-channel logout URL, which
 * Google and Entra do not call, and for SAML the ACS and the service
 * provider's metadata, which is also its entity ID. */
function RegisterURLs({ provider }: { provider: SignOnProvider }) {
  const { t } = useTranslation();
  const copy = (value: string) => (
    <CopyValue
      value={value}
      copyLabel={t('identity.copy')}
      copiedLabel={t('identity.copied')}
      mono
    />
  );
  if (provider.saml) {
    return (
      <Stack gap={12}>
        <p>{t('identity.signOn.admin.registerSaml')}</p>
        <FactList layout="stacked">
          <Fact label={t('identity.signOn.admin.entityId')}>{copy(provider.clientId)}</Fact>
          <Fact label={t('identity.signOn.admin.acs')}>{copy(provider.saml.acsUrl)}</Fact>
          <Fact label={t('identity.signOn.admin.spMetadata')}>
            {copy(provider.saml.metadataUrl)}
          </Fact>
        </FactList>
      </Stack>
    );
  }
  return (
    <Stack gap={12}>
      <p>
        {t(
          provider.kind === 'oidc'
            ? 'identity.signOn.admin.registerBoth'
            : 'identity.signOn.admin.register',
        )}
      </p>
      <FactList layout="stacked">
        <Fact label={t('identity.signOn.admin.redirect')}>{copy(provider.redirectUrl)}</Fact>
        {provider.kind === 'oidc' && (
          <Fact label={t('identity.signOn.admin.logout')}>
            {copy(provider.backChannelLogoutUrl)}
          </Fact>
        )}
      </FactList>
    </Stack>
  );
}
