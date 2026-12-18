// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';

import { AppliedTemplates } from './applied';
import { Gallery } from './gallery';

/** Settings → AI → Templates: the gallery to apply a template from, and
 * the templates applied, each with what it created. */
export function TemplatesPage() {
  return (
    <Stack gap={24}>
      <Gallery />
      <AppliedTemplates />
    </Stack>
  );
}
