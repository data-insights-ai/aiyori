// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

export type Role = 'admin' | 'member' | 'compliance';

const roles: readonly Role[] = ['member', 'admin', 'compliance'];

/** The role picker of the invitation and service account forms, and of
 * each account in the list (labelled with its name there). A service
 * account is never a compliance account (withoutCompliance). */
export function RoleSelect({
  value,
  onChange,
  label,
  disabled,
  withoutCompliance,
}: {
  value: Role;
  onChange: (role: Role) => void;
  label?: string;
  disabled?: boolean;
  withoutCompliance?: boolean;
}) {
  const { t } = useTranslation();
  const id = useId();
  const offered = withoutCompliance === true ? roles.filter((r) => r !== 'compliance') : roles;
  return (
    <Select
      id={id}
      label={label ?? t('identity.admin.role')}
      hideLabel={label !== undefined}
      value={value}
      disabled={disabled ?? false}
      onChange={(event) => {
        onChange(offered.find((r) => r === event.target.value) ?? 'member');
      }}
    >
      {offered.map((r) => (
        <option key={r} value={r}>
          {t(`identity.role.${r}`)}
        </option>
      ))}
    </Select>
  );
}
