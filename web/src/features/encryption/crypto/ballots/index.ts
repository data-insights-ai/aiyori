// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed poll's ballots on the device (ADR 0038, "Polls, sealed"):
// sealed under the epoch's exporter secret, opened, kept and backed up.
export { type Ballot, Ballots, type KeptBallot, type OpenedBallot, decodeBallot } from './ballots';
