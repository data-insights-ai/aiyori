// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The tab's own notification sound: a short two-tone chime made with Web
// Audio, so it needs no file. Browsers let a page play sound only after the
// person interacted with it, so the first key or click of the session
// unlocks it; until then, or where the browser refuses, it stays silent and
// nothing else changes.

/** The fewest milliseconds between two chimes: a message that brings a
 * notification and a new-message alert sounds once. */
const quiet = 1500;
/** How many alert keys are remembered against a second chime. */
const remembered = 200;

let context: AudioContext | undefined;
let last = -Infinity;
const played: string[] = [];

/** Creates the audio context on the first interaction of the session; call
 * from a key or pointer event. */
export function unlockChime() {
  if (context || typeof AudioContext === 'undefined') return;
  try {
    context = new AudioContext();
    void context.resume().catch(() => undefined);
  } catch {
    context = undefined;
  }
}

/** Plays the chime once for an alert key (a notification's id) and at most
 * every `quiet` milliseconds; false when it was not its turn. A push of the
 * same notification plays nothing here. */
export function chimeOnce(key: string, now = Date.now()): boolean {
  if (played.includes(key) || now - last < quiet) return false;
  played.push(key);
  if (played.length > remembered) played.shift();
  last = now;
  play();
  return true;
}

function play() {
  if (context?.state !== 'running') return;
  try {
    const gain = context.createGain();
    gain.connect(context.destination);
    const start = context.currentTime;
    gain.gain.setValueAtTime(0.0001, start);
    gain.gain.exponentialRampToValueAtTime(0.2, start + 0.02);
    gain.gain.exponentialRampToValueAtTime(0.0001, start + 0.45);
    for (const [i, frequency] of [880, 1320].entries()) {
      const tone = context.createOscillator();
      tone.frequency.value = frequency;
      tone.connect(gain);
      tone.start(start + i * 0.12);
      tone.stop(start + 0.45);
    }
  } catch {
    // A browser that refuses sound leaves the alert as it is.
  }
}

/** Forgets what played, for tests. */
export function resetChime() {
  played.length = 0;
  last = -Infinity;
}
