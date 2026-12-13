// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

/** A tool's name as people read it on a confirmation's choices and a
 * receipt: Aiyori's own outbound tools in words, a connector's tool by
 * the name its server gives it. */
export function useToolName(): (tool: string) => string {
  const { t, i18n } = useTranslation();
  return (tool) => (i18n.exists(`trust.tool.${tool}`) ? t(`trust.tool.${tool}`) : tool);
}
