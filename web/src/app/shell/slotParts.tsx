// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The parts features add to the signed-in frame (their manifests' notices
// and background), which the desk's Shell and the PhoneShell mount: each in
// its own boundary, so one that fails leaves the frame and the others.
import { slot } from '../../features/slots';
import { PartBoundary } from '../../ui/PartBoundary';

/** The notices features add above every signed-in page. */
export function Notices() {
  return slot('notices').map((Notice, i) => (
    <PartBoundary key={i}>
      <Notice />
    </PartBoundary>
  ));
}

/** The parts the frame keeps mounted: they show nothing, or only a
 * question while one is asked. */
export function BackgroundParts() {
  return slot('background').map((Part, i) => (
    <PartBoundary key={i}>
      <Part />
    </PartBoundary>
  ));
}
