// MCPB selects by OS but not CPU. Run the matching bundled binary, never a download.
const { spawn } = require('node:child_process');
const { chmodSync, statSync } = require('node:fs');
const { join } = require('node:path');

const windows = process.platform === 'win32';
const os = windows ? 'windows' : process.platform;
const arch = process.arch === 'x64' ? 'amd64' : process.arch;
const binary = join(__dirname, 'bin', `${os}_${arch}${windows ? '.exe' : ''}`);
const info = statSync(binary, { throwIfNoEntry: false });
if (!info?.isFile()) {
  console.error(`Huragok does not support ${os}/${arch}`);
  process.exit(1);
}
// Some ZIP extractors discard the executable bit.
if (!windows && !(info.mode & 0o100)) chmodSync(binary, 0o755);
const child = spawn(binary, ['mcp'], { stdio: 'inherit' });
for (const signal of ['SIGINT', 'SIGTERM']) {
  process.on(signal, () => child.kill(signal));
}
child.on('error', err => {
  console.error(err.message);
  process.exitCode = 1;
});
child.on('exit', code => { process.exitCode = code ?? 1; });
