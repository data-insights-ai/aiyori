// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ProblemError, problemType, Unreachable } from '../../../api/problem';
import type { DocumentCommit } from '../queries';
import { documentSchema as schema, emptyDocument } from '../schema';
import { type CommitJson, moveOver, readCommit } from '../steps';
import type { Wire } from './session';

/** The server's document: orders commits by its rule. */
export class Server {
  doc = schema.nodeFromJSON(emptyDocument);
  commits: DocumentCommit[] = [];
  /** Fails the next calls, or loses the answer of a stored commit. */
  failing: unknown;
  losing = false;
  /** How many versions back a commit may be made. */
  keepsUp = Number.POSITIVE_INFINITY;

  wire: Wire = {
    send: (c) => {
      if (this.failing !== undefined) return Promise.reject(this.failing as Error);
      const known = this.commits.some((k) => k.ref === c.ref);
      if (!known && this.commits.length - c.version > this.keepsUp)
        return Promise.reject(
          new ProblemError(409, 'Behind', undefined, problemType('document-behind')),
        );
      const stored = this.store(c);
      if (!this.losing) return Promise.resolve(stored);
      this.losing = false;
      return Promise.reject(new Unreachable(new Error('lost')));
    },
    after: (version) =>
      this.failing === undefined
        ? Promise.resolve(this.commits.filter((c) => c.version > version).slice(0, 2))
        : Promise.reject(this.failing as Error),
  };

  store(c: CommitJson): DocumentCommit {
    const known = this.commits.find((k) => k.ref === c.ref);
    if (known) return known;
    const others = this.commits
      .filter((k) => k.version > c.version)
      .flatMap((k) => readCommit(schema, k).steps);
    const { doc, kept } = moveOver(this.doc, readCommit(schema, c).steps, others);
    this.doc = doc;
    const commit = {
      version: this.commits.length + 1,
      ref: c.ref,
      steps: kept.map((k) => k.step.toJSON() as Record<string, unknown>),
      createdAt: '2026-12-23T10:00:00Z',
    };
    this.commits.push(commit);
    return commit;
  }
}

/** An editor's hooks (EditorHooks) where nothing around it listens. */
export const noHooks = {
  channelId: 'c1',
  placeholder: () => '',
  nameOf: (id: string) => id,
  onCaret: () => undefined,
  onKey: () => false,
  onLink: () => undefined,
  onComment: () => undefined,
};
