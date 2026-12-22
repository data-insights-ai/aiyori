// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { addChannel, addDirect, addMessage, state } from './chatState';
import { mockAccounts, mockAllAccounts } from '../../identity/mocks/identity';
import { notifyMe, notifyWorkflowPaused, reactedToMine } from '../../notify/mocks/notifyState';
import { addReaction } from './chatExtraState';
import { generatedName, sampleTexts } from '../../../mocks/scale';
import { assistantAccounts } from '../../assistant/mocks/assistants';
import { researchAgent } from '../../invocations/mocks/agents';
import type { components } from '../../../api/schema.gen';
import { addPoll, answerForm, closeForm, forms } from './formState';

type NewPoll = components['schemas']['NewPoll'];

const minute = 60_000;

/** Who writes and when: the nth colleague, the nth step of seven minutes
 * from thirty days ago, so ids and times grow together, as on the server. */
interface Seed {
  me: string;
  someone: (n: number) => string;
  people: string[];
  at: (n: number) => string;
}

const text = (n: number) => sampleTexts[n % sampleTexts.length] ?? '';

/** The large seed of the chat mock (scale.ts): #company-wide with 600
 * messages to page back through and 120 mentions, 320 public channels with
 * Ada in every eighth and some unread messages, and 30 direct
 * conversations; a workflow notice without a channel, and reactions to
 * one of Ada's messages. */
export function seedLargeChat() {
  const [ada] = mockAccounts();
  if (!ada) return;
  const people = mockAllAccounts()
    .filter((u) => u.kind === 'person' && u.id !== ada.id)
    .map((u) => u.id);
  const start = Date.now() - 30 * 24 * 60 * minute;
  const seed: Seed = {
    me: ada.id,
    people,
    someone: (n) => people[n % people.length] ?? ada.id,
    at: (n) => new Date(start + n * 7 * minute).toISOString(),
  };
  seedCompany(seed);
  notifyWorkflowPaused(new Date().toISOString());
  for (let n = 0; n < 320; n += 1) seedChannel(seed, n);
  for (let n = 0; n < 30; n += 1) {
    const direct = addDirect([ada.id, seed.someone(n * 7)]);
    addMessage(direct.id, seed.someone(n * 7), text(n), { createdAt: seed.at(3000 + n) });
  }
  seedAgents(seed);
  seedPolls(seed);
}

/** #agents-at-work: answers of an outside agent and of an assistant, for
 * the sweep's look at their badges (docs/explanation/agents.md, "Askers are told"). */
function seedAgents({ me, at }: Seed) {
  const assistant = assistantAccounts()[0];
  const c = addChannel('agents-at-work', me, [me], { createdAt: at(3100) });
  addMessage(c.id, me, `<@${researchAgent.id}> what changed in the release notes?`, {
    createdAt: at(3101),
  });
  const reply = addMessage(c.id, researchAgent.id, 'Two fixes and the new export.', {
    createdAt: at(3102),
  });
  // It is no member: its reply names what its call read.
  reply.readGrant = { grant: 'message', documents: false };
  if (assistant)
    addMessage(c.id, assistant.id, 'The export is described in the handbook.', {
      createdAt: at(3103),
    });
}

function seedCompany({ me, people, someone, at }: Seed) {
  const company = addChannel('company-wide', me, [me, ...people.slice(0, 200)], {
    topic: text(2),
    description: text(3),
  });
  for (let i = 0; i < 600; i += 1)
    addMessage(company.id, someone(i), text(i), { createdAt: at(i) });
  state.reads.set(company.id, state.messages.at(-20)?.id ?? '');
  for (const m of state.messages.filter((x) => x.channelId === company.id).slice(-120))
    notifyMe(
      'mention',
      { channelId: company.id, messageId: m.id, actorId: m.authorId },
      m.createdAt,
    );
  // Ada's own message with the reactions of three, and her entry about them.
  const mine = addMessage(company.id, me, text(600), { createdAt: at(600) });
  for (const [i, emoji] of ['👍', '🎉', '👍'].entries()) {
    const who = someone(i);
    addReaction(mine.id, emoji, who);
    reactedToMine({ channelId: company.id, messageId: mine.id }, who);
  }
}

/** The nth public channel, of 3 to 42 members; one Ada is in has six
 * messages, unread in every third. */
function seedChannel({ me, people, someone, at }: Seed, n: number) {
  const joined = n % 8 === 0;
  const members = people.slice(n % 50, (n % 50) + 3 + (n % 40));
  const c = addChannel(generatedName(n), someone(n), joined ? [me, ...members] : members, {
    topic: n % 5 === 0 ? '' : text(n),
    createdAt: at(600 + n),
  });
  if (!joined) return;
  for (let i = 0; i < 6; i += 1)
    addMessage(c.id, someone(n + i), text(n + i), { createdAt: at(1000 + n * 6 + i) });
  state.reads.set(c.id, state.messages.at(n % 3 === 0 ? -6 : -1)?.id ?? '');
}

/** #team-polls: a poll in each of its modes, for the sweep's look at them
 * (docs/explanation/documents-and-polls.md, "Polls"): an open ballot with votes, an anonymous one open
 * and one closed with its counts, and a final choice of several, closed. */
function seedPolls({ me, people, at }: Seed) {
  const team = people.slice(0, 6);
  const c = addChannel('team-polls', me, [me, ...team], { createdAt: at(3200) });
  const vote = (messageId: string, selected: string[][]) => {
    selected.forEach((s, i) => {
      answerForm(messageId, {
        userId: team[i] ?? me,
        action: 'vote',
        values: { choice: { selected: s } },
        answeredAt: at(3210 + i),
      });
    });
  };
  const poll = (n: number, author: string, question: string, p: NewPoll) => {
    const m = addMessage(c.id, author, question, { createdAt: at(3201 + n) });
    addPoll(m.id, question, p);
    return m.id;
  };
  const talks = poll(0, team[0] ?? me, 'Which talks do you attend on Friday?', {
    options: ['Postgres at scale', 'Accessible forms', 'Go generics'],
    multiple: true,
    votes: 'final',
  });
  const close = (messageId: string) => {
    const f = forms.get(messageId);
    if (f) closeForm(f);
  };
  vote(talks, [['1', '2'], ['2'], ['2', '3'], ['1']]);
  close(talks);
  const standup = poll(1, me, 'Move the standup to 9:30?', {
    options: ['Yes', 'No'],
    ballot: 'anonymous',
  });
  vote(standup, [['1'], ['1'], ['2'], ['1']]);
  close(standup);
  const retro = poll(2, team[1] ?? me, 'Who should lead the next retro?', {
    options: ['Carla', 'Devika', 'Someone new'],
    ballot: 'anonymous',
  });
  vote(retro, [['2'], ['3']]);
  const offsite = poll(3, team[2] ?? me, 'Where do we hold the offsite?', {
    options: ['Vienna', 'Graz', 'Linz', 'Salzburg'],
    closesAt: new Date(Date.now() + 2 * 24 * 60 * minute).toISOString(),
  });
  vote(offsite, [['1'], ['2'], ['1'], ['4'], ['1']]);
}
