// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, ChoiceGroup, TextArea, TextField } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import type { SignOnProvider } from './signOnQueries';

type Kind = SignOnProvider['kind'];

/** The kinds in the order Add provider offers them. */
const kinds: readonly Kind[] = ['google', 'entra', 'oidc', 'saml'];

/** A provider's fields as the form holds them. */
export interface Fields {
  kind: Kind;
  name: string;
  issuer: string;
  tenantId: string;
  clientId: string;
  clientSecret: string;
  domains: string;
  /** A SAML identity provider's metadata, pasted, or its URL. */
  metadata: string;
  metadataUrl: string;
  /** A SAML identity provider's entity ID, once its metadata is in. */
  entityId: string;
  verifiesAddresses: boolean;
}

const blank: Fields = {
  kind: 'google',
  name: '',
  issuer: '',
  tenantId: '',
  clientId: '',
  clientSecret: '',
  domains: '',
  metadata: '',
  metadataUrl: '',
  entityId: '',
  verifiesAddresses: false,
};

/** A SAML provider's fields: the metadata URL and the word on addresses. */
const samlFieldsOf = (saml: NonNullable<SignOnProvider['saml']>) => ({
  metadataUrl: saml.idpMetadataUrl ?? '',
  verifiesAddresses: saml.verifiesAddresses,
});

export const fieldsOf = (p?: SignOnProvider): Fields =>
  p
    ? {
        ...blank,
        kind: p.kind,
        name: p.name,
        issuer: p.kind === 'oidc' ? p.issuer : '',
        tenantId: p.tenantId ?? '',
        clientId: p.clientId,
        domains: p.signUpDomains.join('\n'),
        ...(p.saml ? { ...samlFieldsOf(p.saml), entityId: p.issuer } : {}),
      }
    : blank;

// Entra ID's SAML: its entity ID, the same in its pasted metadata, and the
// host of its metadata URL. The server refuses the word on addresses for it.
const entraEntityId = /^https:\/\/sts\.windows\.net\/[0-9a-f-]{36}\/$/;
const entraMetadata = /entityID="https:\/\/sts\.windows\.net\/[0-9a-f-]{36}\/"/;
const entraMetadataUrl = /^https:\/\/login\.microsoftonline\.com\//i;

/** Whether the identity provider is Entra ID's SAML, whose address is
 * the user's Email, which any admin of the tenant sets to any domain. */
const entraSaml = (fields: Fields) =>
  entraEntityId.test(fields.entityId) ||
  entraMetadata.test(fields.metadata) ||
  entraMetadataUrl.test(fields.metadataUrl.trim());

/** A SAML provider's part of a change: new metadata when pasted, the URL
 * (empty stops fetching) and the admin's word on addresses. */
const samlBody = (fields: Fields, was?: SignOnProvider) => {
  const metadataUrl = fields.metadataUrl.trim();
  return {
    verifiesAddresses: fields.verifiesAddresses && !entraSaml(fields),
    ...(metadataUrl !== '' || was?.saml?.idpMetadataUrl ? { idpMetadataUrl: metadataUrl } : {}),
    ...(fields.metadata.trim() === '' ? {} : { idpMetadata: fields.metadata }),
  };
};

/** An OpenID Connect provider's client: an empty secret keeps the stored one. */
const clientBody = (fields: Fields) => ({
  clientId: fields.clientId.trim(),
  ...(fields.clientSecret === '' ? {} : { clientSecret: fields.clientSecret }),
});

/** The body of a provider's change, against was when it exists: only
 * its kind's fields. */
export const bodyOf = (fields: Fields, was?: SignOnProvider) => ({
  kind: fields.kind,
  name: fields.name.trim(),
  signUpDomains: fields.domains.split(/[\s,]+/).filter(Boolean),
  ...(fields.kind === 'saml' ? samlBody(fields, was) : clientBody(fields)),
  ...(fields.kind === 'oidc' ? { issuer: fields.issuer.trim() } : {}),
  ...(fields.kind === 'entra' ? { tenantId: fields.tenantId.trim().toLowerCase() } : {}),
});

/** Google Workspace, Microsoft Entra ID, another OpenID Connect provider or SAML 2.0. */
export function KindChoice({ kind, onChange }: { kind: Kind; onChange: (kind: Kind) => void }) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <ChoiceGroup
      legend={t('identity.signOn.admin.kind')}
      name={`${id}-kind`}
      appearance="cards"
      value={kind}
      onChange={(value) => {
        onChange(kinds.find((k) => k === value) ?? 'oidc');
      }}
      options={kinds.map((value) => ({
        value,
        label: t(`identity.signOn.admin.kinds.${value}.label`),
        description: t(`identity.signOn.admin.kinds.${value}.hint`),
      }))}
    />
  );
}

/** The field only a kind has: the issuer of another OpenID Connect
 * provider, the tenant of Entra ID; Google's issuer is fixed. A tenant
 * stays once set: its links name its people, so another tenant is a new
 * provider. */
function KindFields({ fields, onChange, existing }: FieldsProps) {
  const { t } = useTranslation();
  const id = useId();
  if (fields.kind === 'google') return null;
  if (fields.kind === 'saml')
    return <SamlFields fields={fields} onChange={onChange} existing={existing} />;
  if (existing && fields.kind === 'entra') return <p>{t('identity.signOn.admin.tenantFixed')}</p>;
  const key = fields.kind === 'oidc' ? 'issuer' : 'tenantId';
  return (
    <TextField
      id={`${id}-${key}`}
      label={t(`identity.signOn.admin.${key}`)}
      hint={t(`identity.signOn.admin.${key}Hint`)}
      value={fields[key]}
      onChange={(event) => {
        onChange({ ...fields, [key]: event.target.value });
      }}
      required
      maxLength={key === 'issuer' ? 2048 : 36}
      mono
    />
  );
}

/** What each part of the form gets. */
interface FieldsProps {
  fields: Fields;
  onChange: (fields: Fields) => void;
  existing: boolean;
}

/** What a part of the form uses: texts, an id prefix and a change
 * handler per text field. */
function useFieldParts(fields: Fields, onChange: (fields: Fields) => void) {
  const { t } = useTranslation();
  const id = useId();
  const field = (key: keyof Fields) => (event: { target: { value: string } }) => {
    onChange({ ...fields, [key]: event.target.value });
  };
  return { t, id, field };
}

/** A SAML identity provider: its metadata pasted or its URL, and whether
 * it verifies addresses. A new one has no metadata yet, as the identity
 * provider needs Aiyori's entity ID first; an existing one keeps its
 * metadata when both stay as they are. */
function SamlFields({ fields, onChange, existing }: FieldsProps) {
  const { t, id, field } = useFieldParts(fields, onChange);
  const entra = entraSaml(fields);
  const verifies = (
    <Checkbox
      id={`${id}-verifies`}
      label={t('identity.signOn.admin.verifiesAddresses')}
      description={t(
        entra
          ? 'identity.signOn.admin.verifiesAddressesEntra'
          : 'identity.signOn.admin.verifiesAddressesHint',
      )}
      checked={fields.verifiesAddresses && !entra}
      disabled={entra}
      onChange={(event) => {
        onChange({ ...fields, verifiesAddresses: event.target.checked });
      }}
    />
  );
  if (!existing) {
    return (
      <>
        <p>{t('identity.signOn.admin.samlFirstStep')}</p>
        {verifies}
      </>
    );
  }
  return (
    <>
      <TextField
        id={`${id}-metadata-url`}
        label={t('identity.signOn.admin.metadataUrl')}
        hint={t('identity.signOn.admin.metadataUrlHint')}
        value={fields.metadataUrl}
        onChange={field('metadataUrl')}
        maxLength={2048}
        mono
      />
      <TextArea
        id={`${id}-metadata`}
        label={t('identity.signOn.admin.metadata')}
        hint={t('identity.signOn.admin.metadataKeep')}
        value={fields.metadata}
        rows={4}
        onChange={field('metadata')}
        maxLength={262144}
      />
      {verifies}
    </>
  );
}

/** The client of an OpenID Connect provider; for an existing one the secret may stay empty. */
function ClientFields({ fields, onChange, existing }: FieldsProps) {
  const { t, id, field } = useFieldParts(fields, onChange);
  return (
    <>
      <TextField
        id={`${id}-client`}
        label={t('identity.signOn.admin.clientId')}
        value={fields.clientId}
        onChange={field('clientId')}
        required
        maxLength={512}
        mono
      />
      <TextField
        id={`${id}-secret`}
        type="password"
        autoComplete="off"
        label={t('identity.signOn.admin.clientSecret')}
        hint={t(
          existing
            ? 'identity.signOn.admin.clientSecretKeep'
            : 'identity.signOn.admin.clientSecretHint',
        )}
        value={fields.clientSecret}
        onChange={field('clientSecret')}
        maxLength={1024}
      />
    </>
  );
}

/** A provider's fields for its kind. */
export function ProviderFields({ fields, onChange, existing }: FieldsProps) {
  const { t, id, field } = useFieldParts(fields, onChange);
  return (
    <>
      <TextField
        id={`${id}-name`}
        label={t('identity.signOn.admin.name')}
        hint={t('identity.signOn.admin.nameHint')}
        value={fields.name}
        onChange={field('name')}
        required
        maxLength={100}
      />
      <KindFields fields={fields} onChange={onChange} existing={existing} />
      {fields.kind !== 'saml' && (
        <ClientFields fields={fields} onChange={onChange} existing={existing} />
      )}
      <TextArea
        id={`${id}-domains`}
        label={t('identity.signOn.admin.domains')}
        hint={t('identity.signOn.admin.domainsHint')}
        value={fields.domains}
        rows={3}
        onChange={field('domains')}
      />
    </>
  );
}
