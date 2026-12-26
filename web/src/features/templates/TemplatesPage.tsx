// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useNavigate, useSearch } from '@tanstack/react-router';

import { AppliedTemplates } from './applied';
import { Gallery } from './gallery';
import { templatesSearch } from './search';

/** Settings → AI → Templates: the gallery to apply a template from, and
 * the templates applied, each with what it created. */
export function TemplatesPage() {
  const { from } = templatesSearch(useSearch({ strict: false }));
  const navigate = useNavigate();
  return (
    <Stack gap={24}>
      <Gallery
        from={from}
        onSaved={() => {
          void navigate({ to: '/settings/ai/templates', search: {}, replace: true });
        }}
      />
      <AppliedTemplates />
    </Stack>
  );
}
