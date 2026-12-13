// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { addReaction } from './chatExtraState';
import { addMessage, state } from './chatState';
import { addForm } from './formState';
import { mockAccounts } from '../../identity/mocks/identity';

const minute = 60_000;

/** Reactions, the deploy bot's form and a second followed thread on top of chatSeed.ts, seeded
 * after it so its ids stay as the tests know them: the release thread in
 * #engineering has one new reply for Ada, the Friday thread in #general two. */
export function seedChatExtras() {
  const [ada, bob, carla, devika] = mockAccounts();
  if (!ada || !bob || !carla || !devika) return;
  const find = (start: string) => state.messages.find((m) => m.markdown.startsWith(start));
  const react = (start: string, emoji: string, people: string[]) => {
    const m = find(start);
    if (m) for (const id of people) addReaction(m.id, emoji, id);
  };
  react('Welcome to', '👋', [carla.id, devika.id, ada.id]);
  react('Welcome to', '🎉', [devika.id]);
  react('Good morning!', '☕', [bob.id]);
  react('Good morning!', '🙌', [ada.id, carla.id]);
  react('Release **v0.4**', '🚀', [carla.id, ada.id]);
  react('Release **v0.4**', '✅', [devika.id]);
  react('The flaky test', '💡', [bob.id]);
  const deployed = find('**Deployed**');
  if (deployed) {
    seedDeployApproval(deployed.id);
    // A webhook's message attachment, as the API shows it (Message.cards).
    deployed.cards = [
      {
        color: 'good',
        title: 'Pipeline 1287',
        titleLink: 'https://ci.example.org/pipelines/1287',
        text: 'All **42** checks passed.',
        fields: [
          { title: 'Branch', value: 'main', short: true },
          { title: 'Duration', value: '6 min', short: true },
        ],
        footer: 'CI',
      },
    ];
  }

  const friday = find('The office is closed');
  if (!friday) return;
  const ago = (minutes: number) => new Date(Date.now() - minutes * minute).toISOString();
  const reply = (author: string, text: string, minutes: number) =>
    addMessage(friday.channelId, author, text, {
      createdAt: ago(minutes),
      threadRootId: friday.id,
    });
  reply(ada.id, 'I will work from home that day.', 23 * 60);
  reply(bob.id, 'Same here. Is the lunch on Tuesday then?', 30);
  reply(carla.id, 'Yes, Tuesday at noon.', 8);
}

/** The deploy bot's message in #engineering asks to promote the release:
 * buttons and a short form (A2UI) whose answers go to the webhook's
 * action URL. */
function seedDeployApproval(messageId: string) {
  addForm(messageId, {
    ui: {
      components: [
        {
          id: 'root',
          component: 'Column',
          children: ['ask', 'facts', 'note', 'window', 'buttons'],
        },
        { id: 'ask', component: 'Text', text: 'Promote v0.4 to production?', variant: 'heading' },
        {
          id: 'facts',
          component: 'Table',
          columns: ['Service', 'Version'],
          rows: [
            ['api', 'v0.4'],
            ['web', 'v0.4'],
          ],
        },
        {
          id: 'note',
          component: 'TextField',
          label: 'Note for the release log',
          name: 'note',
          maxLength: 200,
        },
        {
          id: 'window',
          component: 'ChoicePicker',
          label: 'When',
          name: 'window',
          required: true,
          options: [
            { value: 'now', label: 'Now' },
            { value: 'tonight', label: 'Tonight' },
          ],
        },
        { id: 'buttons', component: 'Row', children: ['approve', 'reject'] },
        {
          id: 'approve',
          component: 'Button',
          label: 'Approve',
          action: 'approve',
          variant: 'primary',
        },
        { id: 'reject', component: 'Button', label: 'Reject', action: 'reject', variant: 'danger' },
      ],
    },
  });
}
