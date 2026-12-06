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
bunx cf-fs login # 登录 Cloudflare
bunx cf-fs deploy <tag> <用户名> <密码> # 部署实例
bunx cf-fs mount r2 <tag> / # 创建并挂载托管 R2 桶到 /
```

如需接入 S3 兼容存储，可选挂载到任意路径（不存在的目录会自动创建）：

```bash
bunx cf-fs mount s3 <tag> /s3 \
  --endpoint <url> \
  --bucket <name> \
  --access-key-id <id> \
  --access-key-secret <secret>
```

每个实例使用唯一的 tag，部署时指定的用户名和密码用于访问云盘。

除初始化部署外，CLI 还提供实例生命周期管理（查看、更新与销毁）、R2 与 S3 存储后端的挂载与卸载、自定义域名绑定以及 mTLS 客户端证书签发与吊销等功能。完整用法可通过 `bunx cf-fs --help` 查看。

> [!WARNING]
> 使用 CLI 销毁实例会永久删除该实例的 Worker、Durable Objects 元数据、所有托管 R2 桶及**其中的数据**。

## 抽象

- WebDAV 协议由 [Nephele](https://github.com/sciactive/nephele) 实现。访问层将 WebDAV 与浏览器请求转换为文件系统操作。
- 文件系统层为两种访问方式提供统一的路径、目录、锁与多挂载点语义。
- 内置存储驱动支持 R2 与 S3 兼容对象存储保存文件内容，并通过 Durable Objects 管理元数据、锁与挂载表。

使用类 POSIX 接口，因此你可以自行接入新的访问协议和存储后端，并在同一棵目录树中挂载多个存储后端。

## 性能测试

在同一多挂载实例下同时挂载托管 Cloudflare R2 与阿里云 OSS（`oss-ap-northeast-1`，东京），使用 HTTP keep-alive 预热连接各采样 10 次（单位：毫秒）。

```mermaid
flowchart LR
    client["客户端"] --> cernet["北京教育网"]
    cernet --> proxy["自建 Hysteria 2 代理<br/>上下行 100 Mbps"]
    proxy --> aliyun["阿里云东京"]
    aliyun --> edge["Cloudflare 接入点（NRT）"]
    edge --> r2["R2 桶（APAC）"]
    edge --> oss["阿里云 OSS（东京）"]
```

### 串行请求（p50 / p95 ms）

| 操作                         | R2 响应头   | OSS 响应头  | R2 端到端   | OSS 端到端  |
| ---------------------------- | ----------: | ----------: | ----------: | ----------: |
| HEAD 嵌套路径下的文件        |   130 / 161 |   195 / 386 |   130 / 161 |   195 / 386 |
| GET 1 MiB                    |   241 / 259 |   150 / 168 |   321 / 338 |   227 / 458 |
| Range GET，从 1 MiB 读 4 KiB |   210 / 346 |   123 / 146 |   210 / 346 |   124 / 146 |
| PROPFIND Depth 1             |   125 / 158 |   125 / 133 |   125 / 158 |   125 / 133 |
| PUT 覆盖 4 KiB               | 532 / 1,038 |   288 / 452 | 532 / 1,038 |   288 / 452 |
| PUT 覆盖 1 MiB               | 777 / 1,320 |   401 / 475 | 777 / 1,320 |   401 / 475 |

### 大文件

每项采样 3 次。Hysteria 2 代理将链路限制在 100 Mbps（约 12 MiB/s），因此这里的吞吐受客户端链路限制，而非后端。分片上传将 10 MiB 拆成两个 5 MiB 分片并行发送。

| 操作                       | R2 p50   | R2 MiB/s | OSS p50  | OSS MiB/s |
| -------------------------- | -------: | -------: | -------: | --------: |
| PUT（6 MiB）               | 1,366 ms |     4.39 | 1,022 ms |      5.87 |
| GET（6 MiB）               | 1,132 ms |     5.30 |   766 ms |      7.83 |
| 分片上传（10 MiB）         | 2,006 ms |     4.99 | 1,511 ms |      6.62 |

### 并发覆盖

每批同时发起 4 个 PUT，每种情况 3 批（批次耗时，单位 ms）。

| 写入目标 | 单请求大小 | R2                     | OSS                    |
| -------- | ---------: | ---------------------: | ---------------------: |
| 四个文件 |      4 KiB |         897, 739, 464  |         934, 413, 308  |
| 同一文件 |      4 KiB |  3,938, 4,834, 4,867   |  2,855, 4,781, 4,732   |
| 四个文件 |      1 MiB |      1,329, 998, 1,003 |       1,172, 691, 687  |
| 同一文件 |      1 MiB |  6,323, 6,378, 5,501   |  4,241, 5,104, 5,080   |

写同一文件时由 inode 锁串行化，写不同文件则并行执行。
