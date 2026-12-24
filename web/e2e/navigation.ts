// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Locator, type Page } from '@playwright/test';

// Each helper is one action a person takes, in their terms (roles and
// accessible names). Where an action lives moves with the design, at a
// desk and on a phone; a move changes the helper here, not the specs.

/** Whether the window has the phone's layout (src/ui/media.ts). */
export function onPhone(page: Page): boolean {
  return (page.viewportSize()?.width ?? 1280) <= 720;
}

/** On a phone, goes back from a conversation, a thread or details to the
 * tab bar's screens, one back arrow at a time. */
async function toTabs(page: Page) {
  const tabs = page.getByRole('navigation', { name: 'Sections of the app' });
  const main = page.getByRole('main');
  const back = main
    .getByRole('link', { name: /^Back to / })
    .or(main.getByRole('button', { name: /^Back to / }))
    .first();
  for (let step = 0; step < 3; step++) {
    await expect(tabs.or(back).first()).toBeVisible();
    if (await tabs.isVisible()) return tabs;
    await back.click();
  }
  await expect(tabs).toBeVisible();
  return tabs;
}

/** The list of conversations, named "Workspace": the sidebar at a desk,
 * the start screen on a phone, which this goes to first. */
export async function conversations(page: Page): Promise<Locator> {
  const list = page.getByRole('navigation', { name: 'Workspace' });
  if (onPhone(page) && !(await list.isVisible())) {
    await (await toTabs(page)).getByRole('link', { name: 'Chats' }).click();
  }
  await expect(list).toBeVisible();
  return list;
}

/** Opens a conversation, or a list such as Threads, from the list. */
export async function openConversation(page: Page, name: string | RegExp) {
  await (await conversations(page)).getByRole('link', { name }).first().click();
}

/** Starts a new direct message: the dialog that asks to whom. */
export async function newMessage(page: Page) {
  await (await conversations(page)).getByRole('button', { name: 'New message' }).click();
}

/** Opens the direct conversation with the person a search finds, from
 * "New message". */
export async function openDirect(page: Page, search: string, person: string | RegExp) {
  await newMessage(page);
  await page.getByRole('combobox', { name: 'Write to' }).fill(search);
  await page.getByRole('option', { name: person }).click();
  await page.getByRole('button', { name: 'Open conversation' }).click();
}

/** Opens Activity: the start page at a desk, its tab on a phone. */
export async function openActivity(page: Page) {
  if (onPhone(page)) await (await toTabs(page)).getByRole('link', { name: /^Activity/ }).click();
  await expect(page.getByRole('heading', { name: 'Activity', level: 1 })).toBeVisible();
}

/** The desk's bell, named Activity with what it counts. */
export const bell = (page: Page) => page.getByRole('button', { name: /^Activity(, \d+ to do)?$/ });

/** Shows Activity's items and returns their list: the bell's panel at a
 * desk, the Activity tab on a phone. */
export async function activityList(page: Page): Promise<Locator> {
  if (onPhone(page)) {
    await openActivity(page);
    return page.getByRole('main').getByRole('list', { name: 'What needs you' });
  }
  await bell(page).click();
  const panel = page.getByRole('dialog', { name: 'Activity' });
  await expect(panel).toBeVisible();
  return panel.getByRole('list', { name: 'What needs you' });
}

/** Expects how many items Activity lists where it is counted: the bell at
 * a desk, the Activity tab on a phone. */
export async function expectWaiting(page: Page, count: number) {
  if (onPhone(page))
    await expect(
      (await toTabs(page)).getByRole('link', { name: `Activity ${String(count)} to do` }),
    ).toBeVisible();
  else await expect(bell(page)).toHaveAccessibleName(`Activity, ${String(count)} to do`);
}

/** On a phone, opens the You tab: the person's own page. */
async function openYou(page: Page) {
  await (await toTabs(page)).getByRole('link', { name: 'You' }).click();
  await expect(page.getByRole('heading', { name: 'You', level: 1 })).toBeVisible();
}

/** Opens the settings or the administration: the sidebar's foot at a
 * desk, the You tab on a phone. */
export async function openPlace(page: Page, where: 'Settings' | 'Administration') {
  if (onPhone(page)) {
    await openYou(page);
    await page.getByRole('main').getByRole('link', { name: where, exact: true }).click();
  } else {
    await page
      .getByRole('navigation', { name: 'Workspace' })
      .getByRole('link', { name: where, exact: true })
      .click();
  }
  await expect(page.getByRole('heading', { name: where, level: 1 })).toBeVisible();
}

/** Opens a section of the settings or of the administration as a person
 * does: the page, then the section in its navigation, and of a section
 * with pages (AI) the page named in its strip. */
export async function openTab(
  page: Page,
  where: 'Settings' | 'Administration',
  tab: string,
  subPage?: string,
) {
  await openPlace(page, where);
  await page
    .getByRole('navigation', { name: `${where} sections` })
    .getByRole('link', { name: tab, exact: true })
    .click();
  // The section's content is a region named by its section.
  const section = page.getByRole('region', { name: tab, exact: true });
  await expect(section).toBeVisible();
  if (subPage === undefined) return;
  const link = section
    .getByRole('navigation', { name: `Pages of ${tab}` })
    .getByRole('link', { name: subPage, exact: true });
  await link.click();
  await expect(link).toHaveAttribute('aria-current', 'page');
}

/** Opens the person's own menu, under their name at the foot of the
 * sidebar; a desk's control, the phone has the You tab instead. */
export async function openAccountMenu(page: Page, name: string) {
  await page
    .getByRole('navigation', { name: 'Workspace' })
    .getByRole('button', { name, exact: true })
    .click();
  const menu = page.getByRole('menu', { name: 'Your account' });
  await expect(menu).toBeVisible();
  return menu;
}

/** What a spec that signs out allows (`test.use({ failingRequests })`):
 * signed out, the app asks who is signed in and hears 401. */
export const signedOut = /\/api\/v1\/me$/;

/** Signs out: from the account menu at a desk, the You tab on a phone. */
export async function signOut(page: Page, name: string) {
  if (onPhone(page)) {
    await openYou(page);
    await page.getByRole('main').getByRole('button', { name: 'Sign out', exact: true }).click();
  } else {
    await (
      await openAccountMenu(page, name)
    )
      .getByRole('menuitem', { name: 'Sign out', exact: true })
      .click();
  }
  await expect(page).toHaveURL(/\/sign-in$/);
}

const statusControl = /^(Set a status|Status: )/;

/** Opens the dialog of one's own status: from the account menu at a
 * desk, the You tab on a phone. */
export async function openStatus(page: Page, name: string) {
  if (onPhone(page)) {
    await openYou(page);
    await page.getByRole('main').getByRole('button', { name: statusControl }).click();
  } else {
    await (
      await openAccountMenu(page, name)
    )
      .getByRole('menuitem', { name: statusControl })
      .click();
  }
  const dialog = page.getByRole('dialog', { name: 'Your status' });
  await expect(dialog).toBeVisible();
  return dialog;
}

/** Expects one's own status where one's account shows it. */
export async function expectStatus(page: Page, name: string, status: string) {
  const label = `Status: \u2068${status}\u2069`;
  if (onPhone(page)) {
    await openYou(page);
    await expect(page.getByRole('main').getByRole('button', { name: label })).toBeVisible();
    return;
  }
  const menu = await openAccountMenu(page, name);
  await expect(menu.getByRole('menuitem', { name: label })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(menu).toBeHidden();
}

/** Searches the messages: the app bar's field at a desk; on a phone the
 * field of the results page, which the start screen's Search opens. */
export async function searchMessages(page: Page, query: string) {
  const field = page.getByRole('searchbox', { name: 'Search messages and documents' });
  if (onPhone(page) && !(await field.isVisible())) {
    await conversations(page);
    await page.getByRole('main').getByRole('link', { name: 'Search', exact: true }).click();
  }
  await field.fill(query);
  await field.press('Enter');
}

/** Opens the record the first row of that name opens and returns its side
 * dialog. */
export async function openRecord(page: Page, name: string) {
  await page
    .getByRole('heading', { name, exact: true, level: 3 })
    .getByRole('button', { name, exact: true })
    .first()
    .click();
  const dialog = page.getByRole('dialog', { name, exact: true });
  await expect(dialog).toBeVisible();
  return dialog;
}

/** Presses a collection's create action and returns the dialog it opens,
 * named as the action unless title says otherwise. */
export async function openNew(page: Page, label: string, title = label) {
  await page.getByRole('button', { name: label, exact: true }).click();
  const dialog = page.getByRole('dialog', { name: title, exact: true });
  await expect(dialog).toBeVisible();
  return dialog;
}

/** Sets a filter, the order or a choice above a list by its words: in
 * the filter bar at a desk, a button that opens a menu of its choices; in
 * its Filters sheet where a narrow screen folds it, a list of radios. */
export async function chooseFilter(page: Page, label: string, choice: string) {
  const inBar = page.getByRole('button', { name: new RegExp(`^${label}(: .*)?$`) });
  if (await inBar.isVisible()) {
    await inBar.click();
    await page.getByRole('menuitemradio', { name: choice, exact: true }).click();
    return;
  }
  await page.getByRole('button', { name: /^Filters/ }).click();
  const sheet = page.getByRole('dialog', { name: /Filters/ });
  await sheet
    .getByRole('group', { name: label })
    .getByRole('radio', { name: choice, exact: true })
    .check();
  await sheet.getByRole('button', { name: 'Done' }).click();
}

/** Chooses an item of a conversation's menu from the list: "Options for …"
 * beside its row at a desk; on a phone, which shows no menu beside every
 * row, the conversation's own menu from its name in its header, where
 * moving it sits under "Move to" (a `menuitemradio`). Ends on the list. */
export async function conversationAction(
  page: Page,
  row: string,
  item: string,
  role: 'menuitem' | 'menuitemradio' = 'menuitem',
) {
  const list = await conversations(page);
  if (!onPhone(page)) {
    await list.getByRole('button', { name: `Options for ${row}` }).click();
    await page.getByRole(role, { name: item }).click();
    return;
  }
  await list
    .getByRole('link', { name: new RegExp(`^#?${row}`) })
    .first()
    .click();
  await page.getByRole('heading', { level: 1 }).getByRole('button').first().click();
  if (role === 'menuitemradio') await page.getByRole('menuitem', { name: /^Move to/ }).click();
  await page.getByRole(role, { name: item }).click();
  await conversations(page);
}

/** Chooses a segment of a segmented control (the design system's
 * ChoiceGroup) from the keyboard, the way that works alike at a desk and on
 * a phone, where the segment's label covers its radio. */
export async function chooseSegment(page: Page, group: Locator, name: string) {
  const radio = group.getByRole('radio', { name, exact: true });
  await radio.focus();
  await page.keyboard.press('Space');
  await expect(radio).toBeChecked();
}
