<div align="center">
  <img src=".github/cf-fs-banner.png" alt="cf-fs · WebDAV / Cloudflare R2" width="960" />
  <p><a href="README.md">English</a></p>
</div>

## cf-fs - 基于 Cloudflare 的类 POSIX 文件系统
免费、大带宽、自由接入，支持将多份对象存储挂载为完整目录树。

**Features**

- **开箱即用**：跑在 Cloudflare 免费额度上，提供原生桌面端，也可三条命令上线，无需运维。
- **多云合一**：基于 POSIX 模型在同一目录树下统一挂载任意 R2、S3 与 Azure Blob 存储，可自行接入任何兼容对象存储。
- **使劲蹬**：流畅传输 GiB 级别大文件，由 Cloudflare 提供免费大带宽支持。
- **多端访问**：提供纯 Go 原生桌面端、内置轻量网页端与标准 WebDAV（支持签发客户端证书实现 Windows 资源管理器自动挂载）。

> [!NOTE]
> **在线演示**：[https://cf-fs.p1xel.ink](https://cf-fs.p1xel.ink)（用户名：`public`，密码：`public`）

## 快速入门

前往 [GitHub Releases](https://github.com/YuZiOuO/cf-fs/releases/latest) 下载 Windows、macOS 或 Linux 原生桌面端（纯 Go 构建，无 Electron），图形化管理实例、多云挂载、自定义域名、传输队列与限时分享。本地构建说明见 [packages/desktop](packages/desktop)。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/dark.png">
  <img alt="cf-fs-desktop" src=".github/assets/light.png" width="840">
</picture>

<details>
<summary>使用命令行（CLI）</summary>

请先安装 Bun，以下命令使用 `bunx`：

```bash
bunx cf-fs login # 登录 Cloudflare
bunx cf-fs deploy <tag> <用户名> <密码> # 部署实例
bunx cf-fs mount r2 <tag> / # 创建并挂载托管 R2 桶到 /
```

如需接入 S3 兼容存储或 Azure Blob Storage（完整参数见 `bunx cf-fs mount --help`）：

```bash
bunx cf-fs mount s3 <tag> /s3 --endpoint <url> --bucket <name> --access-key-id <id> --access-key-secret <secret>
bunx cf-fs mount azure <tag> /azure --connection-string <string> --container <name>
```

每个实例使用唯一的 `tag`，部署时指定的用户名和密码用于访问云盘。完整用法可通过 `bunx cf-fs --help` 查看。

> [!WARNING]
> 销毁实例会永久删除该实例的 Worker、Durable Objects 元数据、所有托管 R2 桶及**其中的数据**。

</details>

## 抽象

- **访问层**：WebDAV 协议由 [Nephele](https://github.com/sciactive/nephele) 实现，与内置浏览器界面和原生桌面端共同将请求转换为文件系统操作。
- **文件系统层**：为各类访问方式提供统一的类 POSIX 路径、目录、锁与多挂载点语义。
- **存储驱动层**：内置驱动支持 R2、S3 兼容存储与 Azure Blob Storage 保存文件内容，并通过 Durable Objects 管理元数据、锁与挂载表。

使用类 POSIX 接口，因此你可以自行接入新的访问协议和存储后端，并在同一棵目录树中挂载多个存储后端；如需集成到自定义客户端或自动化流程中，也可直接使用内置的 `cf-fs` TypeScript SDK。
