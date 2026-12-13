// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { TFunction } from 'i18next';

const kilo = 1024;

/** A size in the reader's language: "1 byte", "739 bytes", "1.5 KB",
 * "3.2 MB", "1.2 GB". The units count in 1024s, as the 25 MiB limit does,
 * so the largest file reads "25 MB". */
export function formatSize(bytes: number, t: TFunction, language: string): string {
  if (bytes < kilo) return t('attachments.size.bytes', { count: bytes });
  const [unit, divisor] =
    bytes >= kilo ** 3 ? ['gb', kilo ** 3] : bytes >= kilo ** 2 ? ['mb', kilo ** 2] : ['kb', kilo];
  const value = new Intl.NumberFormat(language, { maximumFractionDigits: 1 }).format(
    bytes / divisor,
  );
  return t(`attachments.size.${unit}`, { value });
}
