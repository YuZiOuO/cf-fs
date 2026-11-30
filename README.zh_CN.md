# cf-fs

[English](README.md)

一键部署免费的轻量、可扩展 WebDAV 云盘。

`cf-fs` 在 Cloudflare Workers 上提供类 POSIX 文件系统，可通过 WebDAV 客户端或内置浏览器界面访问。

即使并发请求由不同的 Worker 实例处理，文件系统也会维护多请求一致性，接入的储存后端只需提供一些原子能力。
不同文件可并行写入，常规读写通过请求内元数据复用和流式传输保持低开销。

## 部署

通过 CLI 部署和管理实例。

```bash
bunx cf-fs deploy <tag> <用户名> <密码>
bunx cf-fs list
bunx cf-fs destroy <tag>
```

缺少凭据时，CLI 会提示如何设置 `CLOUDFLARE_ACCOUNT_ID` 和
`CLOUDFLARE_API_TOKEN`，并给出通过 Wrangler 获取凭据的步骤。
账号需启用 Workers 子域名，令牌需拥有 Workers Scripts 和 R2 Storage 的写权限。

每个实例使用唯一的 tag。`list` 列出每个受管理实例的 tag 和 Worker 地址。
`destroy` 会永久删除该实例的 Worker、专用 R2 桶及其中的数据。

## 抽象分层

- 访问层将 WebDAV 与浏览器请求转换为文件系统操作。
- 文件系统层为两种访问方式提供统一的路径、目录和文件操作语义。
- 默认存储后端通过 R2 保存文件内容，通过 Durable Objects 管理元数据与协调。

使用类POSIX接口，因此你可以自行接入新的访问协议和存储后端。

后续会继续完善管理 CLI 和控制面，并支持在同一个文件系统中挂载多个存储后端。

## 本地开发

运行 `bun install` 安装依赖，然后在 `.dev.vars` 中设置本地凭据。

```text
USERNAME=your-username
PASSWORD=your-password
```

运行 `bun run dev` 启动本地 Worker，或运行 `bun run build` 在 `dist/` 生成 CLI
使用的部署产物。项目使用 [Litmus](https://github.com/notroj/litmus) 套件验证 WebDAV 兼容性。
