// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { MenuDivider, MenuGroup, MenuItem } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { OptionsMenu } from '../OptionsMenu';
import { useMenuEdit } from './menuEdit';
import { focusTarget } from '../sidebarFocus';
import { SectionNameDialog } from './SectionNameDialog';
import {
  change,
  moveSection,
  removeSection,
  type Section,
  type SectionSort,
} from './sidebarLayout';

const sorts: SectionSort[] = ['recent', 'alphabetical', 'unread'];

/** A section's options: its order, moving it up or down (the keyboard's
 * way to what dragging its heading does), and renaming or deleting a
 * section of one's own. */
export function SectionMenu({
  sectionKey: key,
  section,
  name,
  first,
  last,
  after,
}: {
  sectionKey: string;
  /** The section that takes focus when this one is deleted. */
  after: string;
  section: Section;
  name: string;
  first: boolean;
  last: boolean;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [renaming, setRenaming] = useState(false);
  const edit = useMenuEdit(() => {
    setOpen(false);
  });
  const label = t('sidebar.sectionOptions', { name });
  return (
    <>
      <OptionsMenu
        open={open}
        onOpenChange={setOpen}
        label={label}
        focusId={focusTarget.sectionMenu(key)}
      >
        <SortItems
          sort={section.sort}
          choose={(sort) => {
            edit((s) => change(s, key, { sort }), focusTarget.sectionMenu(key));
          }}
        />
        <MenuDivider />
        <MoveItems
          first={first}
          last={last}
          move={(delta) => {
            edit((s) => moveSection(s, key, delta), focusTarget.sectionMenu(key));
          }}
        />
        {section.kind === 'custom' && (
          <OwnSectionItems
            rename={() => {
              setOpen(false);
              setRenaming(true);
            }}
            remove={() => {
              edit((s) => removeSection(s, key), focusTarget.heading(after));
            }}
          />
        )}
      </OptionsMenu>
      {renaming && (
        <SectionNameDialog
          title={t('sidebar.renameTitle')}
          start={name}
          onSave={(next) => {
            edit((s) => change(s, key, { name: next }), focusTarget.sectionMenu(key));
          }}
          onClose={() => {
            setRenaming(false);
          }}
        />
      )}
    </>
  );
}

/** The orders a section takes, the current one checked. */
function SortItems({ sort, choose }: { sort: SectionSort; choose: (sort: SectionSort) => void }) {
  const { t } = useTranslation();
  return (
    <MenuGroup label={t('sidebar.sort.label')}>
      {sorts.map((s) => (
        <MenuItem
          key={s}
          checked={sort === s}
          onSelect={() => {
            choose(s);
          }}
        >
          {t(`sidebar.sort.${s}`)}
        </MenuItem>
      ))}
    </MenuGroup>
  );
}

/** What only a section of one's own has: renaming and deleting it. */
function OwnSectionItems({ rename, remove }: { rename: () => void; remove: () => void }) {
  const { t } = useTranslation();
  return (
    <>
      <MenuDivider />
      <MenuItem onSelect={rename}>{t('sidebar.rename')}</MenuItem>
      <MenuItem tone="danger" onSelect={remove}>
        {t('sidebar.remove')}
      </MenuItem>
    </>
  );
}

/** Moving the section a place up or down, the keyboard's way to dragging it. */
function MoveItems({
  first,
  last,
  move,
}: {
  first: boolean;
  last: boolean;
  move: (delta: number) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <MenuItem
        disabled={first}
        onSelect={() => {
          move(-1);
        }}
      >
        {t('sidebar.moveUp')}
      </MenuItem>
      <MenuItem
        disabled={last}
        onSelect={() => {
          move(1);
        }}
      >
        {t('sidebar.moveDown')}
      </MenuItem>
    </>
  );
}
