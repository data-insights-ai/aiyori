// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The sidebar's sections: their layout, sorting, naming and what one adds to them.
export {
  useEditSidebar,
  useHideConversation,
  useSidebarError,
  useSidebarSections,
} from './sidebarQueries';
export type { Section } from './sidebarLayout';
export {
  addSection,
  arrange,
  change,
  hasUnread,
  moveTo,
  openedNow,
  placeSection,
  sectionKey,
  shownOrder,
  withUnreads,
} from './sidebarLayout';
export type { Arranged, Opened } from './sidebarLayout';
export { AddChannelsMenu } from './AddChannelsMenu';
export { SectionMenu } from './SectionMenu';
export { SectionNameDialog } from './SectionNameDialog';
export { useMenuEdit } from './menuEdit';
