// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Workspace, logoUrl } from '..';

/** The workspace's logo, or nothing when it has none. It is decorative
 * beside the workspace's name, which always shows next to it. */
export function WorkspaceLogo({
  workspace,
  className,
}: {
  workspace: Workspace | undefined;
  className: string;
}) {
  const src = workspace ? logoUrl(workspace) : undefined;
  if (!src) return null;
  return <img className={className} src={src} alt="" />;
}
