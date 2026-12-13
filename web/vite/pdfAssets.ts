// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// pdf.js's data files at /pdfjs/ of the app's own origin, as the page's
// policy allows no other host and no WebAssembly (deploy/web/Caddyfile):
// the character maps of fonts a PDF names without embedding them, the
// standard fonts, and the JavaScript decoders of JPEG 2000 and JBIG2
// images (scans), which the worker loads in place of their WebAssembly
// builds. The PDF viewer (src/features/files/pdf/document.ts) points
// pdf.js here; it fetches a file only when a PDF needs it, so the app
// worker does not precache them (appShell.ts).
import { readdirSync, readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';

import type { Plugin } from 'vite';

/** The folder of the build that holds them. */
export const pdfAssetsFolder = 'pdfjs';

/** Each file's path under the folder, to its source in pdfjs-dist. */
function sources(): Map<string, string> {
  const root = dirname(createRequire(import.meta.url).resolve('pdfjs-dist/package.json'));
  const files = new Map<string, string>();
  for (const dir of ['cmaps', 'standard_fonts'])
    for (const name of readdirSync(join(root, dir)))
      if (!name.startsWith('LICENSE')) files.set(`${dir}/${name}`, join(root, dir, name));
  for (const name of ['openjpeg_nowasm_fallback.js', 'jbig2_nowasm_fallback.js'])
    files.set(`wasm/${name}`, join(root, 'wasm', name));
  return files;
}

export function pdfAssets(): Plugin {
  const files = sources();
  let command = '';
  return {
    name: 'aiyori-pdf-assets',
    configResolved(config) {
      command = config.command;
    },
    configureServer(server) {
      server.middlewares.use(`/${pdfAssetsFolder}`, (req, res, next) => {
        const source = files.get((req.url ?? '').replace(/^\//, '').split('?')[0] ?? '');
        if (!source) {
          next();
          return;
        }
        res.setHeader(
          'Content-Type',
          source.endsWith('.js') ? 'text/javascript' : 'application/octet-stream',
        );
        res.end(readFileSync(source));
      });
    },
    buildStart() {
      if (command !== 'build') return;
      for (const [name, source] of files)
        this.emitFile({
          type: 'asset',
          fileName: `${pdfAssetsFolder}/${name}`,
          source: readFileSync(source),
        });
    },
  };
}
