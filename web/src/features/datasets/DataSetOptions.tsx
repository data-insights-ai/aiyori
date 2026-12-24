// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { DataSet } from './queries';

/** The options of a field that picks a data set: none yet, the one picked
 * while the list does not offer it (another page, not the reader's to
 * see), and those offered. */
export function DataSetOptions({
  choose,
  picked,
  offered,
}: {
  choose: string;
  picked: { id: string; label: string };
  offered: readonly DataSet[];
}) {
  const known = offered.some((d) => d.id === picked.id);
  return (
    <>
      <option value="">{choose}</option>
      {picked.id !== '' && !known && <option value={picked.id}>{picked.label}</option>}
      {offered.map((d) => (
        <option key={d.id} value={d.id}>
          {d.name}
        </option>
      ))}
    </>
  );
}
