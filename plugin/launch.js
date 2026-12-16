#!/usr/bin/env node
// Starts browserfriend over stdio: the plugin's MCP command and the npm package's bin. The binary is
// BF_BIN if set; otherwise the one npm installed with the package, in its platform's package
// (browserfriend-darwin-arm64 and so on, optional dependencies at the same version); otherwise the
// release pinned in release.json (its URL and each platform's SHA-256), downloaded once into
// ~/.browserfriend/bin/<version>/ and checked against the pinned hash before it ever runs. The plugins
// have no node_modules, so they download. Once a new version is in place, older ones are removed (one
// still running is left for the next update). Arguments are passed on; stdout belongs to MCP, so every
// message goes to stderr.
'use strict';

const { spawn } = require('node:child_process');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const fail = (message) => {
  process.stderr.write(`browserfriend: ${message}\n`);
  process.exit(1);
};

async function binary() {
  if (process.env.BF_BIN) return process.env.BF_BIN;

  const release = JSON.parse(fs.readFileSync(path.join(__dirname, 'release.json'), 'utf8'));
  const windows = process.platform === 'win32';
  const platform = `${windows ? 'windows' : process.platform}-${{ x64: 'amd64', arm64: 'arm64' }[process.arch]}`;
  const sum = release.sha256[platform];
  if (!sum) fail(`no release for ${platform}; install with: go install github.com/singh-pk/browserfriend/cmd/browserfriend@latest, then set BF_BIN`);

  const installed = fromPackage(platform, windows, release.version);
  if (installed) return installed;

  const executable = path.join(os.homedir(), '.browserfriend', 'bin', release.version, windows ? 'browserfriend.exe' : 'browserfriend');
  if (fs.existsSync(executable)) return executable;

  const name = `browserfriend-${platform}${windows ? '.exe' : ''}`;
  process.stderr.write(`browserfriend: downloading ${release.version} for ${platform}\n`);
  const response = await fetch(release.url + name);
  if (!response.ok) fail(`download of ${release.url + name} failed: ${response.status}`);
  const data = Buffer.from(await response.arrayBuffer());
  const got = crypto.createHash('sha256').update(data).digest('hex');
  if (got !== sum) fail(`${name} has SHA-256 ${got}, not the pinned ${sum}: not running it`);

  fs.mkdirSync(path.dirname(executable), { recursive: true });
  const temporary = `${executable}.${process.pid}.tmp`;
  fs.writeFileSync(temporary, data, { mode: 0o755 });
  fs.renameSync(temporary, executable);

  const bin = path.dirname(path.dirname(executable));
  for (const old of fs.readdirSync(bin)) {
    if (old !== release.version) {
      try {
        fs.rmSync(path.join(bin, old), { recursive: true });
      } catch {}
    }
  }

  return executable;
}

// fromPackage is the binary in the platform's package npm installed next to this one, when it is the
// pinned version; npm checked it against the registry's hash as it installed it.
function fromPackage(platform, windows, version) {
  try {
    const manifest = require.resolve(`browserfriend-${platform}/package.json`);
    if (`v${JSON.parse(fs.readFileSync(manifest, 'utf8')).version}` !== version) return null;
    const executable = path.join(path.dirname(manifest), windows ? 'browserfriend.exe' : 'browserfriend');
    return fs.existsSync(executable) ? executable : null;
  } catch {
    return null; // not installed: optional dependencies turned off, another platform, or a plugin
  }
}

binary().then(
  (executable) => {
    // BF_LAUNCHER tells browserfriend setup that this copy came from npm, so clients should start it with npx.
    const child = spawn(executable, process.argv.slice(2), { stdio: 'inherit', windowsHide: true, env: { ...process.env, BF_LAUNCHER: 'node' } });
    for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.on(signal, () => child.kill(signal));
    child.on('error', (err) => fail(`${executable} could not start: ${err.message}`));
    child.on('exit', (code, signal) => process.exit(code ?? 128 + (os.constants.signals[signal] || 0)));
  },
  (err) => fail(err.message)
);
