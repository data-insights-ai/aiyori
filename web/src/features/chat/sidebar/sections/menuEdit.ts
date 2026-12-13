// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useFocusAfter } from '../sidebarFocus';
import type { Section } from './sidebarLayout';
import { useEditSidebar } from './sidebarQueries';

/** A change of the sidebar from a menu, which closes it too: what it
 * changed shows in the sidebar, and focus goes to `focus`
 * (sidebarFocus.focusTarget) once it does. */
export function useMenuEdit(close: () => void) {
  const { edit } = useEditSidebar();
  const focusAfter = useFocusAfter();
  return (change: (sections: Section[]) => Section[], focus: string) => {
    close();
    edit(change);
    focusAfter(focus);
  };
}
