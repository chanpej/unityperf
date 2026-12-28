// 把 UnityPerf 网页版下载到网站的 public/unityperf。放进网站的 scripts 目录，构建前运行。
// 默认取最新版；设置环境变量 UNITYPERF_VERSION=v0.2.12 可以固定版本。
import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

const version = process.env.UNITYPERF_VERSION;
const source = process.env.UNITYPERF_URL
  ?? `https://github.com/chanpej/unityperf/releases/${version ? `download/${version}` : 'latest/download'}/unityperf-web.tar.gz`;
const target = resolve('public/unityperf');
const next = `${target}.new`;

const response = await fetch(source);
if (!response.ok) throw new Error(`下载 UnityPerf 失败：HTTP ${response.status} ${source}`);
rmSync(next, { recursive: true, force: true });
mkdirSync(next, { recursive: true });
writeFileSync(join(next, 'web.tar.gz'), Buffer.from(await response.arrayBuffer()));
// 在目标目录里解压，避免部分 tar 把 Windows 盘符当成远程主机。
execFileSync('tar', ['-xzf', 'web.tar.gz'], { cwd: next, stdio: 'inherit' });
rmSync(join(next, 'web.tar.gz'));
const installed = JSON.parse(readFileSync(join(next, 'version.json'), 'utf8')).version;
rmSync(target, { recursive: true, force: true });
renameSync(next, target);
console.log(`UnityPerf 网页版 ${installed} 已更新到 ${target}`);
