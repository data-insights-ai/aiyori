// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// The driver of a browser run (docs/explanation/agent-tools.md), run as nobody in a sandbox of
// the browser image: it starts Playwright MCP over stdio with a profile in
// memory (--isolated), so no run sees another's cookies or storage, takes
// the steps of steps.json in order through the tools listed below and no
// other (never browser_run_code_unsafe or browser_evaluate), and writes
// what each step returned to result.json, its screenshots beside it, in
// the folder the work role downloads from. Every request of the browser
// passes the run's rules on its host (gate.json) in a proxy of its own.
// Playwright MCP is not a security boundary; the sandbox is.
import { spawn } from 'node:child_process';
import http from 'node:http';
import net from 'node:net';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import readline from 'node:readline';

const home = '/tmp/browser';
const out = '/tmp/browser/result';
const maxText = 30000;

// The only tools a step may call, by its action.
const tools = {
  navigate: (s) => ['browser_navigate', { url: s.url }],
  back: () => ['browser_navigate_back', {}],
  snapshot: () => ['browser_snapshot', {}],
  screenshot: (s) => ['browser_take_screenshot', { type: 'jpeg', scale: 'css', fullPage: Boolean(s.fullPage) }],
  click: (s) => ['browser_click', { element: s.element ?? '', target: s.target }],
  type: (s) => ['browser_type', { element: s.element ?? '', target: s.target, text: s.text, submit: Boolean(s.submit) }],
  press: (s) => ['browser_press_key', { key: s.key }],
  select: (s) => ['browser_select_option', { element: s.element ?? '', target: s.target, values: s.values }],
  hover: (s) => ['browser_hover', { element: s.element ?? '', target: s.target }],
  wait: (s) => ['browser_wait_for', s.text ? { text: s.text, time: s.seconds } : { time: s.seconds }],
};

mkdirSync(out, { recursive: true });
const steps = JSON.parse(readFileSync('steps.json', 'utf8'));

// Every request of the browser goes through the gate: a proxy here, on
// the loopback, that Chromium must use for loopback addresses too. It
// reads each request's host as Chromium sent it, canonical by the URL
// standard as the work role reads it (browser/host.go), applies the run's
// rules on browser/<host> to it, redirects and links included, and
// passes what they admit on to the sandbox's way out, HTTPS_PROXY.
const gate = JSON.parse(readFileSync('gate.json', 'utf8'));
const named = new Set(gate.hosts ?? []);
// An IPv4-mapped IPv6 literal is its IPv4 address; one that embeds an
// IPv4 address otherwise (IPv4-compatible, NAT64) is no host.
const canonical = (raw) => {
  let host;
  try { host = new URL(`http://${raw}/`).hostname.replace(/\.$/, ''); } catch { return null; }
  const mapped = /^\[::ffff:([0-9a-f]{1,4}):([0-9a-f]{1,4})\]$/.exec(host);
  if (mapped) {
    const [a, b] = [parseInt(mapped[1], 16), parseInt(mapped[2], 16)];
    return `${a >> 8}.${a & 255}.${b >> 8}.${b & 255}`;
  }
  if (/^\[64:ff9b:(:|1:)/.test(host) || (/^\[::[0-9a-f]{1,4}(:[0-9a-f]{1,4})?\]$/.test(host) && host !== '[::1]')) return null;
  return host;
};
// As hostTargets: browser/<host>, and browser/.<domain> of a name and of
// each parent, so a rule on browser/.evil.example covers its subdomains.
const hostTargets = (host) => {
  const targets = [`browser/${host}`];
  if (host.startsWith('[') || /^\d+\.\d+\.\d+\.\d+$/.test(host)) return targets;
  for (let d = host; d; d = d.includes('.') ? d.slice(d.indexOf('.') + 1) : '') targets.push(`browser/.${d}`);
  return targets;
};
const matches = (p, t) => p === t || (p.endsWith('*') && t.startsWith(p.slice(0, -1)));
// The call named a host, which hooks checked and the person may have
// confirmed; any other host a confirm rule covers nobody can confirm now.
// Without the person's yes the browser reaches only the hosts its steps
// navigate to, so neither a redirect nor a click nor a page's resources
// carry it, and what it read, to a host nobody named.
const admits = (host) => {
  if (gate.denyAll || (!gate.confirmed && !named.has(host))) return false;
  const targets = ['browser', ...hostTargets(host)];
  return (gate.rules ?? []).every((r) => {
    const applies = r.tool && (!r.targets?.length || targets.some((t) => r.targets.some((p) => matches(p, t))));
    if (r.action === 'allow') return applies;
    if (r.action === 'confirm' && named.has(host)) return true;
    return !applies;
  });
};
const upstream = process.env.HTTPS_PROXY ? new URL(process.env.HTTPS_PROXY) : null;
const proxy = http.createServer((req, res) => {
  let target;
  try { target = new URL(req.url); } catch { res.writeHead(400).end(); return; }
  const host = canonical(target.host.replace(/:\d+$/, ''));
  if (!host || !admits(host) || !['http:'].includes(target.protocol)) { res.writeHead(403).end(); return; }
  const via = upstream
    ? { host: upstream.hostname, port: upstream.port, path: req.url }
    : { host: target.hostname, port: target.port || 80, path: target.pathname + target.search };
  const out = http.request({ ...via, method: req.method, headers: req.headers }, (r) => {
    res.writeHead(r.statusCode ?? 502, r.headers);
    r.pipe(res);
  });
  out.on('error', () => res.destroy());
  req.pipe(out);
});
proxy.on('connect', (req, socket, head) => {
  const m = /^(.+):(\d+)$/.exec(req.url ?? '');
  const host = m && canonical(m[1]);
  socket.on('error', () => {});
  if (!host || !admits(host)) { socket.end('HTTP/1.1 403 Forbidden\r\n\r\n'); return; }
  const out = upstream ? net.connect(Number(upstream.port), upstream.hostname) : net.connect(Number(m[2]), m[1].replace(/^\[|\]$/g, ''));
  out.on('error', () => socket.destroy());
  out.once('connect', () => {
    if (upstream) out.write(`CONNECT ${req.url} HTTP/1.1\r\nHost: ${req.url}\r\n\r\n`);
    else socket.write('HTTP/1.1 200 Connection Established\r\n\r\n');
    out.write(head);
    out.pipe(socket);
    socket.pipe(out);
  });
});
await new Promise((ready) => proxy.listen(0, '127.0.0.1', ready));

const args = ['/app/cli.js', '--headless', '--browser', 'chromium', '--no-sandbox', '--isolated', '--block-service-workers',
  '--output-dir', `${home}/files`, '--viewport-size', '1280x720', '--timeout-navigation', '30000', '--timeout-action', '5000'];
// Chromium takes no proxy from the environment, and goes to the loopback
// without one unless told.
args.push('--proxy-server', `http://127.0.0.1:${proxy.address().port}`, '--proxy-bypass', '<-loopback>');
// WebRTC sends UDP around a proxy; Chromium keeps it to the proxy only.
writeFileSync(`${home}/config.json`, JSON.stringify({ browser: { launchOptions: { args: ['--force-webrtc-ip-handling-policy=disable_non_proxied_udp'] } } }));
args.push('--config', `${home}/config.json`);
const mcp = spawn('node', args, { cwd: home, env: { ...process.env, HOME: home }, stdio: ['pipe', 'pipe', 'ignore'] });

let next = 0;
const waiting = new Map();
readline.createInterface({ input: mcp.stdout }).on('line', (line) => {
  let msg;
  try { msg = JSON.parse(line); } catch { return; }
  waiting.get(msg.id)?.(msg);
  waiting.delete(msg.id);
});
mcp.on('exit', () => { for (const done of waiting.values()) done({ error: { message: 'the browser stopped' } }); });
const send = (msg) => mcp.stdin.write(JSON.stringify({ jsonrpc: '2.0', ...msg }) + '\n');
const call = (method, params) => new Promise((done) => { const id = ++next; waiting.set(id, done); send({ id, method, params }); });

const result = { steps: [] };
const init = await call('initialize', { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'aiyori', version: '1' } });
if (init.error) {
  result.error = 'the browser did not start';
} else {
  send({ method: 'notifications/initialized' });
  let shots = 0;
  for (const step of steps) {
    const [name, params] = tools[step.action](step);
    const res = await call('tools/call', { name, arguments: params });
    const done = { action: step.action, ok: !res.error && !res.result?.isError, text: '' };
    for (const c of res.result?.content ?? []) {
      if (c.type === 'text') done.text += c.text;
      if (c.type === 'image' && c.mimeType === 'image/jpeg') {
        done.screenshot = `shot-${++shots}.jpeg`;
        writeFileSync(`${out}/${done.screenshot}`, Buffer.from(c.data, 'base64'));
      }
    }
    if (res.error) done.text = res.error.message ?? 'the step failed';
    // The code Playwright ran and links to its own files say nothing to
    // the model; the page does.
    done.text = done.text.replace(/### Ran Playwright code\n```js\n[\s\S]*?```\n?/g, '')
      .replace(/- \[(Snapshot|Screenshot of [^\]]*)\]\([^)]*\)\n?/g, '').slice(0, maxText);
    result.steps.push(done);
    if (!done.ok) break;
  }
}
writeFileSync(`${out}/result.json`, JSON.stringify(result));
mcp.kill();
process.exit(0);
