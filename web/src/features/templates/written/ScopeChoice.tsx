// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ModeChoice } from '../../../ui/page/settings';
import { type Viewer } from '../queries';
import type { TemplateScope } from './queries';

/** The scopes the policy lets the person write, their own first. */
export function writableScopes(viewer: Viewer | undefined): TemplateScope[] {
  return [
    ...(viewer?.mayWritePerson ? (['person'] as const) : []),
    ...(viewer?.mayWriteWorkspace ? (['workspace'] as const) : []),
  ];
}

/** Who sees a template: its author alone, or everyone. */
export function ScopeChoice({
  scopes,
  value,
  onChange,
}: {
  scopes: readonly TemplateScope[];
  value: TemplateScope;
  onChange: (scope: TemplateScope) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <ModeChoice
      name={`${id}-scope`}
      legend={t('templates.written.scope')}
      label={(s) => t(`templates.written.scopeName.${s}`)}
      hint={(s) => t(`templates.written.scopeHint.${s}`)}
      modes={scopes}
      value={value}
      onChange={onChange}
    />
  );
}
