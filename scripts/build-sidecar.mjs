// Builds the Go server as the desktop app's sidecar: desktop/src-tauri/binaries/prdash-<triple>[.exe]
// (the name Tauri's `bundle.externalBin` looks for). Node only, no dependencies.
//
//   node scripts/build-sidecar.mjs [--target <rust target triple>]
//
// The target defaults to the host triple from `rustc -vV`. The web export is built when
// web/out is missing, then copied into server/web, the same way the release workflow embeds it.
import { spawnSync } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, rmSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

/** Rust target triple to Go's GOOS and GOARCH. */
const TARGETS = {
  'x86_64-pc-windows-msvc': ['windows', 'amd64'],
  'aarch64-pc-windows-msvc': ['windows', 'arm64'],
  'x86_64-apple-darwin': ['darwin', 'amd64'],
  'aarch64-apple-darwin': ['darwin', 'arm64'],
  'x86_64-unknown-linux-gnu': ['linux', 'amd64'],
  'aarch64-unknown-linux-gnu': ['linux', 'arm64'],
};

/** `{ goos, goarch }` of a target triple. Throws for a triple the app has no build for. */
export function goTarget(triple) {
  const found = Object.hasOwn(TARGETS, triple) ? TARGETS[triple] : undefined;
  if (!found) throw new Error(`no Go build for the target "${triple}"`);
  return { goos: found[0], goarch: found[1] };
}

/** The file name Tauri expects for the sidecar of a target. */
export function sidecarName(triple) {
  return `prdash-${triple}${triple.includes('windows') ? '.exe' : ''}`;
}

/** The host triple out of the text of `rustc -vV`. */
export function hostTriple(rustcVerbose) {
  const m = /^host:\s*(\S+)\s*$/m.exec(rustcVerbose);
  if (!m) throw new Error('no "host:" line in the output of rustc -vV');
  return m[1];
}

/** The arguments of `go build`. */
export function goBuildArgs(version, out) {
  return ['build', '-trimpath', '-ldflags', `-X main.version=${version}`, '-o', out, './cmd/prdash'];
}

function run(cmd, args, options = {}) {
  const r = spawnSync(cmd, args, { stdio: 'inherit', ...options });
  if (r.error) throw r.error;
  if (r.status !== 0) throw new Error(`${cmd} ${args[0] ?? ''} failed (exit ${String(r.status)})`);
}

function main() {
  const root = resolve(import.meta.dirname, '..');
  const args = process.argv.slice(2);
  const at = args.indexOf('--target');
  if (at !== -1 && !args[at + 1]) throw new Error('--target needs a target triple');
  let triple = at === -1 ? null : args[at + 1];
  if (!triple) {
    const r = spawnSync('rustc', ['-vV'], { encoding: 'utf8' });
    if (r.error || r.status !== 0) throw new Error('cannot run rustc -vV; pass --target <triple>');
    triple = hostTriple(r.stdout);
  }
  const { goos, goarch } = goTarget(triple);
  const version = readFileSync(join(root, 'VERSION'), 'utf8').trim();

  if (!existsSync(join(root, 'web', 'out', 'index.html'))) {
    run(process.platform === 'win32' ? 'pnpm.cmd' : 'pnpm', ['-C', 'web', 'build'], {
      cwd: root,
      shell: process.platform === 'win32',
    });
  }
  const embed = join(root, 'server', 'web');
  mkdirSync(embed, { recursive: true });
  for (const name of readdirSync(embed)) {
    if (name !== '.gitkeep') rmSync(join(embed, name), { recursive: true, force: true });
  }
  cpSync(join(root, 'web', 'out'), embed, { recursive: true });

  const outDir = join(root, 'desktop', 'src-tauri', 'binaries');
  mkdirSync(outDir, { recursive: true });
  const out = join(outDir, sidecarName(triple));
  run('go', goBuildArgs(version, out), {
    cwd: join(root, 'server'),
    env: { ...process.env, CGO_ENABLED: '0', GOOS: goos, GOARCH: goarch },
  });
  console.log(`build-sidecar: ${out}`);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    main();
  } catch (error) {
    console.error(`build-sidecar failed: ${error instanceof Error ? error.message : 'error'}`);
    process.exit(1);
  }
}
