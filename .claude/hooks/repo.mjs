// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Where an edited file lies, and whether the hooks may act on it.
//
// A hook runs from the main checkout's .claude/hooks even when the
// session works in a worktree, and the session's directory may be a
// subfolder, so the checkout comes from git at the file's nearest
// existing directory. A file of any other repository (a stranger's pull
// request cloned to /tmp, a sibling project) is not ours: the hooks would
// run that repository's prettier or Go tool module, which is its code.
// So a checkout counts only when its git common directory is the one of
// the repository this file lives in, after realpath; otherwise the hooks
// do nothing. internal/checks/hooks_test.go holds this.
import { execFileSync } from 'node:child_process';
import { existsSync, realpathSync } from 'node:fs';
import { dirname, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

function git(dir, ...args) {
  return execFileSync('git', ['-C', dir, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim();
}

function commonDir(dir) {
  return realpathSync(git(dir, 'rev-parse', '--path-format=absolute', '--git-common-dir'));
}

/**
 * The checkout of this repository (or one of its worktrees) that holds
 * file, and file's path in it; undefined for a file anywhere else.
 * @returns {{ root: string, path: string } | undefined}
 */
export function locate(file, cwd) {
  const abs = resolve(cwd, file);
  let dir = dirname(abs);
  while (!existsSync(dir) && dirname(dir) !== dir) dir = dirname(dir);
  try {
    if (commonDir(dir) !== commonDir(dirname(fileURLToPath(import.meta.url)))) return undefined;
    const root = git(dir, 'rev-parse', '--show-toplevel');
    // git prints real paths (/private/tmp on macOS); the file's too.
    const path = relative(root, resolve(realpathSync(dir), relative(dir, abs)));
    if (path.startsWith('..')) return undefined;
    return { root, path };
  } catch {
    return undefined;
  }
}
