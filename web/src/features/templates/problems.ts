// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { Problem } from './queries';

/** A problem in the reader's language, by its code and params: the
 * template's own codes, then a workflow's, else the server's English
 * message for a code a later release added. */
export function useProblemText() {
  const { t, i18n } = useTranslation();
  return (p: Problem) => {
    const code = p.code;
    const key = [`templates.problem.${code}`, `workflows.problem.${code}`].find((k) =>
      i18n.exists(k),
    );
    return key ? t(key, { ...(p.params ?? {}), open: '{{', close: '}}' }) : p.message;
  };
}
