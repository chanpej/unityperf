// 构建网页版到 bin/web。需要 Go 和 Node，不需要 wails3。
// 用法：node build/web/build.mjs [--engine-only]
import { execFileSync } from 'node:child_process';
import { copyFileSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { gzipSync } from 'node:zlib';

const root = resolve(import.meta.dirname, '../..');
const generated = join(root, 'frontend/src/web/generated');
const run = (command, args, options = {}) => execFileSync(command, args, { cwd: root, stdio: ['ignore', 'pipe', 'inherit'], encoding: 'utf8', ...options });

mkdirSync(generated, { recursive: true });
const wasm = join(generated, 'unityperf.wasm');
run('go', ['build', '-trimpath', '-buildvcs=false', '-ldflags=-s -w', '-o', wasm, './cmd/unityperf-web'],
  { env: { ...process.env, GOOS: 'js', GOARCH: 'wasm' } });
writeFileSync(join(generated, 'unityperf.bin'), gzipSync(readFileSync(wasm), { level: 9 }));
rmSync(wasm);
// 必须与编译所用的 Go 版本一致。
copyFileSync(join(run('go', ['env', 'GOROOT']).trim(), 'lib/wasm/wasm_exec.js'), join(generated, 'wasm_exec.js'));

if (!process.argv.includes('--engine-only')) {
  const frontend = join(root, 'frontend');
  const node = (script, ...args) => run(process.execPath, [join(frontend, 'node_modules', script), ...args], { cwd: frontend, stdio: 'inherit' });
  node('typescript/bin/tsc');
  node('vite/bin/vite.js', 'build', '--config', 'vite.web.config.ts');
  const { version } = JSON.parse(readFileSync(join(root, 'update.json'), 'utf8'));
  writeFileSync(join(root, 'bin/web/version.json'), JSON.stringify({ version }) + '\n');
}
