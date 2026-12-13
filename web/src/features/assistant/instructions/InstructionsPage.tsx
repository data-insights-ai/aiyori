// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { OrganizationInstructions } from './OrganizationInstructions';

/** /admin/ai/instructions: the organization's instructions for every
 * assistant, which admins change here. */
export function InstructionsPage() {
  return <OrganizationInstructions manage />;
}
