// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** Hands `content` to the person as a file named `name`. */
export function saveFile(content: Blob, name: string) {
  const url = URL.createObjectURL(content);
  const link = document.createElement('a');
  link.href = url;
  link.download = name;
  link.click();
  // The download starts after this task; revoking at once can cancel it.
  setTimeout(() => {
    URL.revokeObjectURL(url);
  }, 0);
}
