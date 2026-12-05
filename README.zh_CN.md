<div align="center">
  <img src=".github/cf-fs-banner.png" alt="cf-fs · WebDAV / Cloudflare R2" width="960" />
  <p><strong>轻量、可扩展、支持大文件的 WebDAV 云盘，一条命令免费部署。</strong></p>
  <p><a href="README.md">English</a></p>
</div>

`cf-fs` 基于 Cloudflare Workers 提供类 POSIX 文件系统框架，可通过 WebDAV 客户端或内置浏览器界面访问，并自行接入储存后端。

- **可并发** — 不同 Worker 实例可并行处理请求，文件系统保持最终一致性。
- **大文件** — 基于零拷贝流式传输与并发分片上传，默认实现支持最高 156 GiB 单文件，突破 Workers 100 MB 请求体与 128 MB 内存限制。
- **可扩展** — 接入新存储后端只需实现少量原子操作。
- **轻量化** — 提供默认存储实现，只需 CLI 和一个 Cloudflare 免费账号，一键部署，开箱即用，随时随地访问和管理。

> [!NOTE]
> **在线演示**：[https://cf-fs.p1xel.ink](https://cf-fs.p1xel.ink)（用户名：`public`，密码：`public`）

## 快速入门

请先安装 Bun，以下命令使用 `bunx`。

```bash
bunx cf-fs login # 登录
bunx cf-fs deploy <tag> <用户名> <密码> # 创建实例
bunx cf-fs list # 列出实例详情
bunx cf-fs destroy <tag> # 销毁实例
bunx cf-fs logout # 登出
```

每个实例使用唯一的 tag。部署时指定的用户名和密码用于访问云盘。

> [!WARNING]
> `destroy` 会永久删除该实例的 Worker、专用 R2 桶及**其中的数据**。

## 抽象

- WebDAV 协议由 [Nephele](https://github.com/sciactive/nephele) 实现。访问层将 WebDAV 与浏览器请求转换为文件系统操作。
- 文件系统层为两种访问方式提供统一的路径、目录和文件操作语义。
- 默认存储后端通过 R2 保存文件内容，通过 Durable Objects 管理元数据与协调。

使用类POSIX接口，因此你可以自行接入新的访问协议和存储后端。

后续会继续完善管理 CLI 和控制面，并支持在同一个文件系统中挂载多个存储后端。

## 自定义域名与客户端证书

```bash
bunx cf-fs domain attach <hostname> <tag> # 绑定自定义域名
bunx cf-fs domain detach <hostname> # 解绑自定义域名
bunx cf-fs domain sign <hostname> # 签发客户端证书
bunx cf-fs domain unsign <hostname> <cert-id> # 吊销客户端证书
bunx cf-fs domain certs <hostname> # 列出有效的客户端证书
```

## 性能测试

使用默认的 R2 + Durable Objects 后端，测试文件系统包含 18 个文件和 4 个目录。

```mermaid
flowchart LR
    client["北京教育网"] --> proxy["阿里云东京<br/>自建 Hysteria 2 代理"]
    proxy --> edge["Cloudflare 接入点（NRT）"]
    edge --> bucket["R2 桶（APAC）"]
```

### 串行请求

| 操作                         | 收到响应头 p50 | 收到响应头 p95 | 端到端 p50 | 端到端 p95 |
| ---------------------------- | -------------: | -------------: | ---------: | ---------: |
| HEAD 嵌套路径下的文件        |            170 |            213 |        170 |        213 |
| GET 1 MiB                    |            144 |            159 |        221 |        239 |
| Range GET，从 1 MiB 读 4 KiB |            103 |            328 |        103 |        328 |
| PROPFIND Depth 1，13 个文件  |             81 |            219 |         81 |        219 |
| PUT 覆盖 4 KiB               |            215 |            419 |        215 |        419 |
| PUT 覆盖 1 MiB               |            394 |            737 |        394 |        737 |

### 并发覆盖

每批同时发起 4 个 PUT。

| 写入目标 |     单请求大小 |      批次耗时（ms） |
| -------- | -------------: | ------------------: |
| 四个文件 |     3.25–4 KiB |            411, 408 |
| 同一文件 |     3.25–4 KiB |                 947 |
| 四个文件 |  832–1,024 KiB |     643, 873, 1,022 |
| 同一文件 |  832–1,024 KiB | 1,578, 1,347, 2,179 |

### Durable Object 内部耗时

| 操作               | 样本数 | p50 | p95 |
| ------------------ | -----: | --: | --: |
| 读取 inode 快照    |     78 |   3 |  10 |
| 元数据 CAS         |     28 |  10 |  10 |
| 尝试获取 inode 锁  |     73 |   9 |  15 |
| 释放 inode 锁      |     30 |   9 |  10 |
