<p align="right"><a href="README.md">English</a></p>

<h1>
  <img src=".github/assets/icon.png" width="36" align="absmiddle" alt="cf-fs" />
  cf-fs：基于 Cloudflare 的类 POSIX 文件系统
</h1>

<p>
  <a href="https://github.com/YuZiOuO/cf-fs/releases/latest"><strong>一键下载</strong></a> ·
  <a href="https://github.com/YuZiOuO/cf-fs/releases/latest"><img src="https://img.shields.io/github/v/release/YuZiOuO/cf-fs?color=2F6FED" alt="Release" align="absmiddle" /></a>
</p>

将 R2、S3 兼容存储与 Azure Blob Storage 挂载为同一棵目录树，运行在 Cloudflare 免费额度上，无需运维，借助其大带宽流畅传输 GiB 级别文件。

提供 Windows / macOS / Linux 原生 Go 桌面端、内置 Web UI 与标准 WebDAV，并支持签发 mTLS 证书直接挂载到 Windows 资源管理器。

面向开发者提供 `bunx` CLI 与 `cf-fs` TypeScript SDK，支持扩展新的存储驱动或上层应用，方便集成到自建客户端与自动化流程中。

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/dark.png" />
    <img alt="cf-fs-desktop" src=".github/assets/light.png" width="780" />
  </picture>
</p>

> [!NOTE]
> **在线演示**：[https://cf-fs.p1xel.ink](https://cf-fs.p1xel.ink)（用户名：`public`，密码：`public`）

## 快速入门

前往 [GitHub Releases](https://github.com/YuZiOuO/cf-fs/releases/latest) 下载桌面端直接运行。

<details>
<summary>使用命令行（CLI）</summary>

请先安装 Bun，以下命令使用 `bunx`：

```bash
# 登录 Cloudflare
bunx cf-fs login

# 部署实例
bunx cf-fs deploy <tag> <用户名> <密码>

# 挂载存储（也支持 s3 / azure，详见 bunx cf-fs mount --help）
bunx cf-fs mount r2 <tag> /
```

每个实例使用唯一的 `tag`，部署时指定的用户名和密码用于访问云盘。完整用法可通过 `bunx cf-fs --help` 查看。

> [!WARNING]
> 销毁实例会永久删除该实例的 Worker、Durable Objects 元数据、所有托管 R2 桶及**其中的数据**。

</details>

## 抽象

- **用户态**：各类客户端与内置应用通过 Shell 层调用文件系统。
- **VFS**：提供统一的类 POSIX 路径、目录树、权限、文件锁与多挂载点语义，隔离上层应用与底层存储。
- **驱动层**：由 SuperBlock 负责 inode、目录项与元数据一致性，ObjectStore 驱动负责对象读写。
