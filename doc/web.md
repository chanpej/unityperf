# 网页版与网站嵌入

网页版是同一套界面和解析代码的另一种构建，只保留离线回放：概览、多轨、内存、功耗和 Unity 日志。录制默认在用户的浏览器里解析，不上传，也不需要后端。网站有后端时，可以[在服务器上预先解析](#多人查看同一份录制)，之后打开不用再等。连接设备、录制、保存存档和帧调试只在桌面版提供。

## 接入网站

1. 把 [fetch-unityperf.mjs](../integrations/web/fetch-unityperf.mjs) 复制到网站的 `scripts` 目录，[UnityPerfViewer.tsx](../integrations/web/UnityPerfViewer.tsx) 复制到组件目录。
2. 在网站的 `package.json` 里加上构建前的下载步骤，并把 `public/unityperf/` 写进 `.gitignore`：

   ```json
   "scripts": {
     "unityperf": "node scripts/fetch-unityperf.mjs",
     "prebuild": "npm run unityperf"
   }
   ```

3. 在页面里使用，外层容器需要有高度：

   ```tsx
   <div style={{ height: '100vh' }}>
     <UnityPerfViewer file="/captures/主城.upac" />
   </div>
   ```

`file` 可以是网址，也可以是 `File` 或 `Blob`，省略时显示欢迎页，用户可以自己选择或拖入文件。录制放在其他域名时，对方需要允许跨域读取（CORS）。不用 React 时，直接写 `<iframe src="/unityperf/index.html?file=/captures/a.upac">` 即可。

## 多人查看同一份录制

在服务器上为每份录制生成一次解析文件，所有人打开时直接读取，不再下载和解析整份录制。开发机上，415 MB、19000 帧的录制在服务器解析约 4 秒，之后每次打开约 0.5 秒，只下载不到 1 MB。截图、调用树和内存快照在看到时才下载。

把 `bin/unityperf-cli.exe` 放到 Windows 服务器上，录制上传完成后运行：

```powershell
unityperf-cli.exe web-view --path "D:\captures\主城.upac"
```

它在录制旁边生成 `主城.upac.view`。`--path` 也可以是目录，会连同子目录一起处理，跳过已是最新的，适合处理已有录制或定时补齐。成功时退出码为 0，结果以 JSON 输出。Node 后端可以这样调用：

```js
import { execFile } from 'node:child_process';
execFile('D:\\tools\\unityperf-cli.exe', ['web-view', '--path', file], (error, stdout) => { if (error) console.error(stdout); });
```

页面代码不用改：打开 `/captures/主城.upac` 时会先找 `/captures/主城.upac.view`。地址规律不同时，用 `view` 属性或 `?view=` 参数指定。没有解析文件、录制大小变了、解析文件版本不同，或服务器不支持分段下载时，自动改为下载整份录制。

- 服务器必须支持分段下载（HTTP Range，返回 206）。IIS、nginx 和 Express 的静态文件服务默认支持，自己写的下载接口通常要另外处理。
- IIS 默认拒绝未知后缀，需要为 `.view` 添加 MIME 类型 `application/octet-stream`。`.upac` 也一样。
- 解析文件与录制一样包含全部内容，访问权限应与录制相同。
- 已解码的存档，解析文件与录制差不多大，要预留约一倍的磁盘空间。
- 覆盖录制或升级 `unityperf-cli.exe` 后再运行一次，过期的会重新生成。解析文件可以随时删除重建。

## 保持同步

推送 `v*` 标签后，[web.yml](../.github/workflows/web.yml) 用该标签的代码构建网页版，附到同名的 GitHub Release。网站每次构建都下载最新版，设置 `UNITYPERF_VERSION=v0.2.12` 可以固定版本。发布新版后需要重新构建网站。

改动界面、解析或存档格式时不需要单独处理网页版。新增的服务方法会自动可用，注意两点：

- 直接调用 Wails 的 Go 代码只放在 `services/desktop.go`。
- 只适合桌面的界面用 `src/lib/platform.ts` 的 `isWeb` 隐藏。

## 本地构建

```powershell
node build/web/build.mjs
```

正式的 `wails3 build` 也会运行这一步。输出在 `bin/web`，并打包为 `bin/unityperf-web.tar.gz`，发布时与 exe 一起提交。解压后可以部署到网站的任意子目录，但不能用 `file://` 直接打开。`index.html`、`theme.js`、`style.css` 和 `version.json` 的文件名不变，网站应避免对它们设置长期缓存；`assets` 里的文件名带哈希，可以长期缓存。网站若设置了 CSP，需要允许 `script-src 'self' 'wasm-unsafe-eval'`、`worker-src 'self'` 和 `img-src 'self' data:`。

## 限制

- 没有解析文件时，浏览器里只用一个线程解析，比桌面版慢。开发机上，415 MB、19000 帧的已解码存档约需 47 秒，476 MB、50000 帧的原始流存档约需 21 秒。
- 内存占用主要取决于帧数，不随文件大小成倍增长。原始流边读边解析，解析后的调用树压缩保存在浏览器内存里；已解码存档的调用树按需从文件读取。上面两份录制的解析内存分别约为 80 MB 和 120 MB，原始流那份另有约 60 MB 压缩数据。
- 打开新录制时会先释放上一份。如果新文件损坏，需要重新打开原来的录制。
- 用网址打开录制且没有解析文件时，浏览器会先下载整个文件。从本机选择或拖入的文件不会整份读入内存。
- 需要支持 `DecompressionStream` 的浏览器：Chrome 或 Edge 113、Firefox 113、Safari 16.4 以上。
