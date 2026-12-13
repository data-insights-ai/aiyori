// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Role } from '../accounts';

/** One invitation to send: an address and a role. */
export interface InviteRow {
  email: string;
  role: Role;
}

/** The invitations in pasted text or a CSV file: one per line, the address
 * first and optionally a role after a comma, semicolon or tab ("ada@example.org,admin").
 * A line without a role takes fallback; a header line ("email,role") and
 * blank lines are skipped. The server checks each address. */
export function parseInvites(text: string, fallback: Role): InviteRow[] {
  const rows: InviteRow[] = [];
  for (const line of text.split(/\r?\n/)) {
    const [rawEmail = '', rawRole = ''] = line
      .split(/[,;\t]/)
      .map((cell) => cell.trim().replace(/^"|"$/g, ''));
    if (rawEmail === '' || rawEmail.toLowerCase() === 'email') continue;
    const role = rawRole.toLowerCase();
    rows.push({ email: rawEmail, role: role === 'admin' || role === 'member' ? role : fallback });
  }
  return rows;
}
