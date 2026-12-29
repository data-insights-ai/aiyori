// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed poll's ballots on the device (docs/explanation/documents-and-polls.md, "Polls, sealed"):
// sealed under the epoch's exporter secret, opened, kept, backed up, and
// admitted by one function.
export { type Admitted, validChoice } from './admit';
export {
  type Ballot,
  Ballots,
  type KeptBallot,
  type ListedBallot,
  type ListedPoll,
  decodeBallot,
} from './ballots';
