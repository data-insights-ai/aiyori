// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The installable app: the web app manifest, the head's tags for it and for
// iOS, and the app worker (src/worker/worker.ts), built as a classic script
// at /sw.js with the list of the build's files it precaches and a version
// from them. Colours come from the design system's tokens.
import { createHash } from 'node:crypto';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { resolve } from 'node:path';

import { build, type HtmlTagDescriptor, type Plugin, type ResolvedConfig } from 'vite';

import { pdfAssetsFolder } from './pdfAssets.ts';

const manifestFile = 'manifest.webmanifest';

/** The page's ground in light and dark, as the design system defines it. */
function themeColours(): { light: string; dark: string } {
  const css = readFileSync(
    createRequire(import.meta.url).resolve('@data-insights-ai/ui/styles.css'),
    'utf8',
  );
  const token = (name: string) => {
    const found = new RegExp(`--di-${name}:\\s*(#[0-9a-fA-F]{6})`).exec(css)?.[1];
    if (!found) throw new Error(`the design system no longer defines --di-${name}`);
    return found;
  };
  return { light: token('paper-ground'), dark: token('night-ground') };
}

function manifest(colours: { light: string }): string {
  const icon = (size: number, purpose: 'any' | 'maskable') => ({
    src: `/icons/${purpose === 'any' ? 'icon' : 'maskable'}-${String(size)}.png`,
    sizes: `${String(size)}x${String(size)}`,
    type: 'image/png',
    purpose,
  });
  return JSON.stringify({
    id: '/',
    name: 'Aiyori',
    short_name: 'Aiyori',
    start_url: '/',
    scope: '/',
    display: 'standalone',
    background_color: colours.light,
    theme_color: colours.light,
    icons: [icon(192, 'any'), icon(512, 'any'), icon(192, 'maskable'), icon(512, 'maskable')],
  });
}

function headTags(colours: { light: string; dark: string }): HtmlTagDescriptor[] {
  const meta = (attrs: Record<string, string>): HtmlTagDescriptor => ({
    tag: 'meta',
    attrs,
    injectTo: 'head',
  });
  const link = (attrs: Record<string, string>): HtmlTagDescriptor => ({
    tag: 'link',
    attrs,
    injectTo: 'head',
  });
  return [
    link({ rel: 'manifest', href: `/${manifestFile}` }),
    // The tab icon: the logo with only the assistant's dot, which stays
    // legible at 16 px; the PNG for browsers without SVG icons.
    link({ rel: 'icon', type: 'image/svg+xml', href: '/icons/favicon.svg' }),
    link({ rel: 'icon', type: 'image/png', href: '/icons/icon-192.png' }),
    link({ rel: 'apple-touch-icon', href: '/icons/apple-touch-icon.png' }),
    meta({ name: 'theme-color', media: '(prefers-color-scheme: light)', content: colours.light }),
    meta({ name: 'theme-color', media: '(prefers-color-scheme: dark)', content: colours.dark }),
    meta({ name: 'mobile-web-app-capable', content: 'yes' }),
    meta({ name: 'apple-mobile-web-app-capable', content: 'yes' }),
    meta({ name: 'apple-mobile-web-app-title', content: 'Aiyori' }),
    meta({ name: 'apple-mobile-web-app-status-bar-style', content: 'default' }),
  ];
}

/** The files the worker precaches: every file of the build but the worker
 * and pdf.js's data, which a PDF fetches as it needs it (pdfAssets.ts), and
 * the icons. */
function shellFiles(bundleFiles: readonly string[], publicDir: string): string[] {
  const icons = existsSync(resolve(publicDir, 'icons'))
    ? readdirSync(resolve(publicDir, 'icons')).map((name) => `icons/${name}`)
    : [];
  return [...bundleFiles.filter((name) => !name.startsWith(`${pdfAssetsFolder}/`)), ...icons]
    .map((name) => `/${name}`)
    .sort();
}

export function appShell(): Plugin {
  const colours = themeColours();
  let config: ResolvedConfig;
  let files: string[] = [];
  let version = '';
  return {
    name: 'aiyori-app-shell',
    configResolved(resolved) {
      config = resolved;
    },
    transformIndexHtml: () => headTags(colours),
    configureServer(server) {
      server.middlewares.use(`/${manifestFile}`, (_req, res) => {
        res.setHeader('Content-Type', 'application/manifest+json');
        res.end(manifest(colours));
      });
    },
    buildStart() {
      if (config.command !== 'build') return;
      this.emitFile({ type: 'asset', fileName: manifestFile, source: manifest(colours) });
    },
    generateBundle: {
      order: 'post',
      handler(_options, bundle) {
        files = shellFiles(Object.keys(bundle), config.publicDir);
        const html = bundle['index.html'];
        const page = html?.type === 'asset' ? String(html.source) : '';
        version = createHash('sha256')
          .update(files.join('\n'))
          .update(page)
          .digest('hex')
          .slice(0, 16);
      },
    },
    async writeBundle() {
      await build({
        configFile: false,
        logLevel: 'warn',
        publicDir: false,
        define: {
          __APP_SHELL__: JSON.stringify(files),
          __APP_VERSION__: JSON.stringify(version),
        },
        build: {
          outDir: resolve(config.root, config.build.outDir),
          emptyOutDir: false,
          sourcemap: false,
          lib: {
            entry: resolve(config.root, 'src/worker/worker.ts'),
            formats: ['iife'],
            name: 'aiyoriWorker',
            fileName: () => 'sw.js',
          },
        },
      });
    },
  };
}
