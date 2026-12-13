// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Page,
  PageHeader,
  PageHeaderTitle,
  PageSections,
  PageSectionsBack,
  PageSectionsMain,
  PageSectionsNav,
  TabNav,
  TabNavGroup,
  TabNavLink,
  Stack,
} from '@data-insights-ai/ui';
import { Link, Outlet, useRouterState } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { useIsCompliance, useIsGuest } from '../../features/identity';
import { type Section, slot } from '../../features/slots';
import { usePageTitle } from '../pageTitle';
import { usePhoneLayout } from '../../ui/media';
import { SectionName } from '../../ui/lists/collection';
import { TopBar } from '../../ui/page/TopBar';

/** The groups of a page of sections, in order: each an i18n key of its
 * name; the features put their sections in them (src/features/slots/). */
const settingsGroups = {
  account: 'sections.settings.account',
  workspace: 'sections.settings.workspace',
  security: 'sections.settings.security',
} as const;

const adminGroups = {
  organization: 'sections.admin.organization',
  records: 'sections.admin.records',
} as const;

/** A section's address. */
function pathOf(section: Section): string {
  return section.route.fullPath as string;
}

interface SectionGroup {
  label: string;
  sections: readonly Section[];
}

/** An entry of the navigation: a section, or the pages of one
 * (`Section.under`), named by its i18n key and reached at its first page. */
interface Entry {
  label: string;
  pages: Section[];
}

/** The navigation's entries of sections in order: the pages of one
 * section become one entry, where its first page stands. */
function entriesOf(sections: readonly Section[]): Entry[] {
  const out: Entry[] = [];
  for (const s of sections) {
    const entry = s.under === undefined ? undefined : out.find((e) => e.label === s.under);
    if (entry) entry.pages.push(s);
    else out.push({ label: s.under ?? s.label, pages: [s] });
  }
  return out;
}

/** The groups of the settings or the administration, each with its
 * sections in the features' order, or after the one they name; a guest
 * gets the sections open to guests, and a compliance account the
 * administration's sections that are its alone. */
function useGroups(key: 'settings' | 'admin'): SectionGroup[] {
  const { t } = useTranslation();
  const guest = useIsGuest();
  const compliance = useIsCompliance();
  const shown = (s: Section) =>
    (!guest || s.guests === true) && (key === 'settings' || (s.compliance === true) === compliance);
  const names: Record<string, string> = key === 'settings' ? settingsGroups : adminGroups;
  return Object.entries(names)
    .map(([group, label]) => ({
      label: t(label),
      sections: placed(slot(key).filter((section) => section.group === group && shown(section))),
    }))
    .filter((g) => g.sections.length > 0);
}

/** The sections in the features' order, each that names another after
 * it, also one that is itself placed after a third (meeting tools after
 * Google Workspace after slash commands); a name not found puts it last. */
function placed(sections: readonly Section[]): Section[] {
  const out = sections.filter((s) => s.after === undefined);
  let left = sections.filter((s) => s.after !== undefined);
  while (left.length > 0) {
    const ready = left.filter((s) => out.some((x) => x.label === s.after));
    const next = ready.length > 0 ? ready : left;
    for (const s of next)
      out.splice(out.findIndex((x) => x.label === s.after) + 1 || out.length, 0, s);
    left = left.filter((s) => !next.includes(s));
  }
  return out;
}

/**
 * A page of sections that are places: one h1 naming the page, the
 * sections in named groups (a vertical navigation, `PageSections`), and
 * the open section under its h2, the region it names. Wide, the
 * navigation stands beside the section; narrow, the page's own address
 * shows the navigation alone and a section shows under a way back to it.
 * The page's own address shows the first section on a wide page. Only the
 * open section's route loads; a link and Back reach a section.
 */
function SectionedPage({
  base,
  title,
  label,
  back,
  groups,
}: {
  base: '/settings' | '/admin';
  title: string;
  /** Names the navigation. */
  label: string;
  /** The way back to the navigation on a narrow page. */
  back: string;
  groups: readonly SectionGroup[];
}) {
  const { t } = useTranslation();
  const { atBase, open, openLabel } = useOpenSection(base, groups, title);
  const phone = usePhoneLayout();
  return (
    // One width for every section: the design system's Page builds another
    // frame per width, and the navigation would be rebuilt, losing focus.
    <Page width="list">
      {phone ? (
        // One bar: back to the navigation from a section, to the You tab from it.
        <TopBar
          title={atBase ? title : openLabel}
          backLabel={atBase ? t('navigation.you') : back}
          back={<Link to={atBase ? '/you' : base} />}
        />
      ) : (
        <PageHeader>
          <PageHeaderTitle>{title}</PageHeaderTitle>
        </PageHeader>
      )}
      <PageSections view={atBase ? 'nav' : 'section'}>
        <PageSectionsNav>
          <TabNav label={label} orientation="vertical">
            {groups.map((group) => (
              <TabNavGroup key={group.label} label={group.label}>
                {entriesOf(group.sections).map((e) => (
                  <TabNavLink
                    key={e.label}
                    active={!(phone && atBase) && open !== undefined && e.pages.includes(open)}
                    render={<Link to={pathOf(e.pages[0] as Section)} />}
                  >
                    {t(e.label)}
                  </TabNavLink>
                ))}
              </TabNavGroup>
            ))}
          </TabNav>
        </PageSectionsNav>
        <PageSectionsMain>
          {!phone && <PageSectionsBack render={<Link to={base} />}>{back}</PageSectionsBack>}
          <OpenSection
            open={open}
            label={openLabel}
            pages={entriesOf(groups.flatMap((g) => g.sections))}
            heading={!phone}
          />
        </PageSectionsMain>
      </PageSections>
    </Page>
  );
}

/** The section the address opens, its name and whether the page's own
 * address is open; it names the browser's tab. A section the person does
 * not see, reached by its address, still names its page; the API refuses
 * its content. */
function useOpenSection(
  base: '/settings' | '/admin',
  groups: readonly SectionGroup[],
  title: string,
) {
  const { t } = useTranslation();
  const path = useRouterState({ select: (s) => s.location.pathname });
  const sections = groups.flatMap((g) => g.sections);
  const atBase = path === base || path === `${base}/`;
  const at = (s: Section) => path === pathOf(s);
  const open =
    sections.find(at) ?? slot(base === '/settings' ? 'settings' : 'admin').find(at) ?? sections[0];
  const openLabel = t(open?.under ?? open?.label ?? '');
  const pageLabel = open?.under === undefined ? openLabel : `${t(open.label)} · ${openLabel}`;
  usePageTitle(atBase ? title : `${pageLabel} · ${title}`);
  return { atBase, open, openLabel };
}

/** The open section under its h2, the region it names; a section of
 * pages with the strip of its pages above the open one. */
function OpenSection({
  open,
  label,
  pages,
  heading,
}: {
  open: Section | undefined;
  label: string;
  pages: Entry[];
  heading: boolean;
}) {
  const { t } = useTranslation();
  const entry = pages.find((e) => open !== undefined && e.pages.includes(open));
  const paged = open?.under !== undefined;
  return (
    <section aria-label={label}>
      {/* The heading keeps the page's rhythm from the section's first card.
          It steps back for a collection of its name (`.section-title`)
          only where it carries that name: the h2 of a section of pages
          names the section, and the collection names the open page. */}
      <Stack gap={24}>
        {heading && (
          <div className={paged ? undefined : 'section-title'}>
            <PageHeader level={2}>
              <PageHeaderTitle>{label}</PageHeaderTitle>
            </PageHeader>
          </div>
        )}
        {paged && entry && <Pages label={label} pages={entry.pages} open={open} />}
        <SectionName value={paged ? t(open.label) : label}>
          <Outlet />
        </SectionName>
      </Stack>
    </section>
  );
}

/** The strip of a section's pages, each its own address. */
function Pages({ label, pages, open }: { label: string; pages: Section[]; open: Section }) {
  const { t } = useTranslation();
  return (
    <TabNav label={t('sections.pages', { section: label })}>
      {pages.map((p) => (
        <TabNavLink key={pathOf(p)} active={p === open} render={<Link to={pathOf(p)} />}>
          {t(p.label)}
        </TabNavLink>
      ))}
    </TabNav>
  );
}

/** /settings: the person's own settings, in sections. */
export function SettingsLayout() {
  const { t } = useTranslation();
  return (
    <SectionedPage
      base="/settings"
      title={t('navigation.settings')}
      label={t('sections.settings.label')}
      back={t('sections.settings.back')}
      groups={useGroups('settings')}
    />
  );
}

/** /admin: the workspace's administration, for admins, and its legal holds
 * for compliance accounts; the API refuses each to anyone else. */
export function AdminLayout() {
  const { t } = useTranslation();
  return (
    <SectionedPage
      base="/admin"
      title={t('navigation.admin')}
      label={t('sections.admin.label')}
      back={t('sections.admin.back')}
      groups={useGroups('admin')}
    />
  );
}
