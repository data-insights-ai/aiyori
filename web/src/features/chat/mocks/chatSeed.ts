// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { mockReleaseHelper } from '../../assistant/mocks/assistants';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockUpload } from '../../files/mocks/attachments';
import { seededAccount } from '../../integrations/mocks/integrationAccounts';
import { acknowledge } from './chatExtraState';
import { addChannel, addDirect, addMessage, state } from './chatState';
import { buildTimesPng, checklistPdf } from './seedFiles';
import { addSystem } from './systemMessages';
import { notifyMe, notifyState } from '../../notify/mocks/notifyState';

const minute = 60_000;

/** The demo of `pnpm dev:mock` and the tests: a few channels with
 * Markdown, a thread, an image and a PDF, an assistant's and a webhook's
 * message, direct conversations, and unread messages in #engineering, one
 * of them mentioning the signed-in person. The release thread's first
 * message in #engineering is urgent and asks for acknowledgements (Carla
 * acknowledged, Ada not yet); Carla's office notice in #general is
 * important.
 * #general is the first channel; #random is Bob's, to join.
 * Ada has four unread notifications and Devika does not want to be disturbed. */
export function seedChat() {
  const [ada, bob, carla, devika] = mockAccounts();
  if (!ada || !bob || !carla || !devika) return;
  const now = Date.now();
  const ago = (minutes: number) => new Date(now - minutes * minute).toISOString();
  const everyone = [ada.id, bob.id, carla.id, devika.id];

  const general = seedGeneral(everyone, ago);

  const deployBot = seededAccount('Deploy bot').id;
  const engineering = addChannel(
    'engineering',
    bob.id,
    [...everyone, deployBot, seededAccount('CI').id],
    {
      topic: 'Builds, reviews and releases',
    },
  );
  const root = addMessage(
    engineering.id,
    bob.id,
    'Release **v0.4** is cut. Before we tag it:\n\n1. run `make test-integration`\n2. check the migration on a copy\n3. read the [operations guide](https://example.org/ops)',
    {
      createdAt: ago(95),
      attachmentIds: [
        mockUpload(engineering.id, 'release-checklist-v0.4.pdf', checklistPdf, bob.id).id,
      ],
      priority: { level: 'urgent', requestAck: true },
    },
  );
  acknowledge(root.id, carla.id, ago(82));
  addMessage(engineering.id, carla.id, 'Integration tests pass on main.', {
    createdAt: ago(80),
    threadRootId: root.id,
  });
  addMessage(engineering.id, ada.id, 'Migration ran on the copy in 2 s. Looks good to me.', {
    createdAt: ago(70),
    threadRootId: root.id,
  });
  addMessage(engineering.id, bob.id, 'Tagging it now, thanks both!', {
    createdAt: ago(65),
    threadRootId: root.id,
    alsoInChannel: true,
  });
  seedReleaseHelper(engineering.id, ago(60));
  // Posted through the incoming webhook "Deploy bot" (integrationState.ts).
  addMessage(
    engineering.id,
    deployBot,
    '**Deployed** `v0.4` to _staging_ ✅\n\n- 12 services updated\n- [Release notes](https://example.org/releases/v0.4)',
    { createdAt: ago(58) },
  );
  state.reads.set(engineering.id, state.messages.at(-1)?.id ?? '');
  addMessage(engineering.id, ada.id, 'Build times since the cache change (the gold line):', {
    createdAt: ago(40),
    attachmentIds: [mockUpload(engineering.id, 'build-times.png', buildTimesPng, ada.id).id],
  });
  addMessage(
    engineering.id,
    devika.id,
    'The flaky test was a timeout:\n\n```go\nctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)\ndefer cancel()\n```\n\n> Shorten timeouts through configuration; no sleeps.',
    { createdAt: ago(12) },
  );
  const review = addMessage(
    engineering.id,
    carla.id,
    `Nice find, <@${devika.id}>. Can you open a PR? <@${ada.id}> could you review it?`,
    { createdAt: ago(5) },
  );
  notifyMe(
    'mention',
    { channelId: engineering.id, messageId: review.id, actorId: carla.id },
    review.createdAt,
  );

  seedSideChannels(ada.id, bob.id, carla.id, ago);

  const withBob = addDirect([ada.id, bob.id]);
  addMessage(withBob.id, bob.id, 'The signing key expires today. Do you have 10 minutes?', {
    createdAt: ago(20),
    priority: { level: 'urgent', requestAck: false },
  });
  addDirect([ada.id, carla.id, devika.id]);

  seedInbox([carla.id, devika.id], [general.id, engineering.id, root.id], ago);
}

/** Carla's private #design, read, which she took over from a deleted
 * account, her archived private #launch, Bob's #random, to join, and
 * Bob's private #leadership, which Ada never sees. */
function seedSideChannels(
  ada: string,
  bob: string,
  carla: string,
  ago: (minutes: number) => string,
) {
  const design = addChannel('design', carla, [ada, carla], {
    kind: 'private',
    topic: 'Mock-ups before they are shared',
  });
  // The deleted account's id names nobody the directory knows any more.
  addSystem(design.id, crypto.randomUUID(), { kind: 'owner', userId: carla }, ago(31 * 60));
  addMessage(design.id, carla, 'The new sidebar is in Figma. Feedback welcome.', {
    createdAt: ago(30 * 60),
  });
  state.reads.set(design.id, state.messages.at(-1)?.id ?? '');
  addChannel('random', bob, [bob, carla], { topic: 'Anything goes' });
  addChannel('launch', carla, [ada, carla], {
    kind: 'private',
    archived: true,
    topic: 'The first launch, kept to read',
  });
  addChannel('leadership', bob, [bob], { kind: 'private' });
}

/** What needs Ada besides Carla's mention: a new reply in the release
 * thread she is in, which chat counts, and a keyword match in #general,
 * which notify keeps. Devika does not want to be disturbed. */
function seedInbox(
  [carla, devika]: [string, string],
  [general, engineering, root]: [string, string, string],
  ago: (minutes: number) => string,
) {
  addMessage(engineering, devika, 'Images are signed and pushed.', {
    createdAt: ago(8),
    threadRootId: root,
  });
  const question = addMessage(general, carla, 'Who writes the release notes this time?', {
    createdAt: ago(3),
  });
  notifyState.settings.keywords = ['release'];
  notifyState.away.add(devika);
  notifyMe(
    'keyword',
    { channelId: general, messageId: question.id, actorId: carla },
    question.createdAt,
  );
}

/** The organization's release helper, a member and the observer of
 * #engineering, reports the tag. */
function seedReleaseHelper(channelId: string, createdAt: string) {
  const helper = mockReleaseHelper();
  if (!helper) return;
  state.members.get(channelId)?.add(helper.id);
  // It observes the channel, so the header shows that an assistant reads it.
  const c = state.channels.find((x) => x.id === channelId);
  if (c) Object.assign(c, { assistantMode: 'observe', observerId: helper.id });
  addMessage(
    channelId,
    helper.id,
    'Tagged **v0.4**. Next: deploy by the [operations guide](https://example.org/ops), then the smoke test.',
    { createdAt },
  );
}

/** #general, the first channel, read to its end. */
function seedGeneral(everyone: string[], ago: (minutes: number) => string) {
  const [ada = '', bob = '', carla = '', devika = ''] = everyone;
  const general = addChannel('general', ada, everyone, {
    topic: 'Announcements and questions for everyone',
  });
  addMessage(general.id, bob, 'Welcome to **Aiyori**!', { createdAt: ago(26 * 60) });
  const closed = addMessage(
    general.id,
    carla,
    'The office is closed on _Friday_. Plans for the day:\n\n- remote day for everyone\n- ~~team lunch~~ moved to next week\n- see https://example.org/calendar',
    { createdAt: ago(25 * 60), priority: { level: 'important', requestAck: false } },
  );
  closed.previews = [
    {
      position: 0,
      url: 'https://example.org/calendar',
      title: 'Team calendar',
      description: 'Holidays, office days and events of the team.',
      siteName: 'Example',
    },
  ];
  addMessage(general.id, ada, 'Thanks, Carla. I put it in the calendar.', {
    createdAt: ago(24 * 60),
  });
  addMessage(general.id, devika, 'Good morning! Coffee machine on 3 is fixed ☕', {
    createdAt: ago(42),
  });
  state.reads.set(general.id, state.messages.at(-1)?.id ?? '');
  return general;
}
