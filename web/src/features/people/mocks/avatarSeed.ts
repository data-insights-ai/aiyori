// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// The avatars of the profile demo (profiles.ts): Bob and Carla have a
// picture, Ada and Devika show their initials. Small PNGs, kept as base64.

const bytes = (base64: string) => Uint8Array.from(atob(base64), (c) => c.charCodeAt(0)).buffer;

export const bobPng = bytes(
  'iVBORw0KGgoAAAANSUhEUgAAAIAAAACAAgMAAAC+UIlYAAAACVBMVEUvb4/y0LBKMiDOcHnAAAABG0lEQVR4nOyTQU7FMAxEUyQ23XOJnoIjsGDuw1FYIp8SUXVSknhiSvWrL/3M6scZ2W/80zQ0NBRpNvvib09PZmafPDlafgzGU6u1Qa/FvN53KGzTBwv+BD1jm6CTLjTYfw1mfcrMqChDQw6hYoSGPYTZjQxmwSIuMCRkvbJUKjJMvAbeWBuGOzWc/7tjwwvvwcpRwzPv31lROUXKlALGPxhIybOCkAgpBRM4gydHUzBh3ZXa0tC1iv6s8MEA/RcTfhdAv0VuoFoA/RZbBB1k/7bFywb6M4oJ3oxfGfwcJYIDwQsFUSG0EBVCC1EjNBAsSwiWlaFhrCkbxpoyNLQhgGMGFmUMFpXBSVnmPG9w1lAu4gKDt0jgkQzfAwDUENcD8Y+qggAAAABJRU5ErkJggg==',
);

export const carlaPng = bytes(
  'iVBORw0KGgoAAAANSUhEUgAAAIAAAACAAgMAAAC+UIlYAAAACVBMVEW4XDjouJAeFhJ3o/eCAAABU0lEQVR4nOyUQY6DMAxFA1I37HuJnKJHYFFfglP0KCwrn3I0TH5wEjvRZEQ7UvndwPcT/nYh7tSpUy1NzE9caxqZmVfcKfLfAOOu1PaA2iOmrV5JwUEPGHoHu0foYE/qAXAvwFxPGTNaKZtAHMIaownsQzAfBDA3FvECwFPUAi8Ro0y0aE8YJbAeAkwSePYAXgJ8CMAJ8HgHMKbA+ibgijr5TuCC+t0ABgCzATgAt24AKZ0FhBCzCYQeNxv46eFsYOsxVwB3Ibq7GhB+/xVwKaC+9ocDnvVr1TSB/c+CKzTJF0Y/xMQ7qQGj/C66DtIm4CSg7MkNC8pEywxX6CoBgiuEIr6NXENSp7JHXEJYBfyo/XgJHzAKEApWiCxCGSKLUIbIIxQhYJshYFtAkTFPWWTMUzaBcgii3wEwzTFgWoAyZTrn3wFlDekiXgBoiyT6JOBrACnSQWA/Y3ljAAAAAElFTkSuQmCC',
);
