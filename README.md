<p align="center"><img src="assets/logo.png" width="96" height="96" alt="Tower"></p>

<h1 align="center">Tower（Linux 版）</h1>

<p align="center"><strong>在 Linux 上整理订阅与节点、选择分流规则，导出给 OpenClash / Nikki / Clashoo / Momo / dae / Honk。</strong></p>

---

> 本仓库是 [kenzok8/openwrt-tower](https://github.com/kenzok8/openwrt-tower) 的 **Linux 移植版**。
> 上游面向 OpenWrt / ImmortalWrt 路由器，管理界面依赖 LuCI 与 rpcd；本仓库让同一套 Go 后端
> 在 Debian 等 Linux 发行版上独立运行，并自带一个 HTTPS Web 控制台。
>
> 订阅凭据与节点密码只保存在本机，不会送往在线转换服务。

---

## 与上游的区别

| | 上游 openwrt-tower | 本仓库 |
|---|---|---|
| 运行平台 | OpenWrt / ImmortalWrt | Debian 13（其它 systemd 发行版应可用，未逐个验证） |
| 管理界面 | LuCI（`luci-app-tower`） | 内置 Web 控制台（`tower web`） |
| 管理通道 | rpcd + ubus ACL | HTTPS + 账号密码 |
| 安装方式 | opkg / apk 软件包 | 一个静态二进制的压缩包 |
| 数据目录 | `/etc/tower` | `/opt/tower` |
| 局域网访问 | 不适用（路由器本机） | 支持，Web 控制台独立监听 |

订阅解析、规则方案与导出格式与上游一致。LuCI 前端源码**原样内嵌、未作修改**，
只是不再需要 OpenWrt 的 LuCI 运行时。

## 功能

**订阅与节点**
- 管理多个订阅和自有节点，查看机场流量与到期，更新订阅，编辑或删除自有节点
- 按订阅来源、协议或单个节点勾选，机场节点与自建节点可组合导出

**规则方案**
- 内置 ACL4SSR、Self-Configuration、kenzok8 方案，也可导入自定义 Clash YAML、subconverter `.ini`、Surge 配置
- 导入规则方案不会导入节点；网络可用时可手动刷新远程规则缓存

**导出**
- 生成 Mihomo YAML、Surge / Shadowrocket 配置、sing-box JSON、dae / Honk 配置，以及单独的节点链接
- 导出前预检目标、协议与规则兼容性；不兼容项必须逐条确认后才导出

### 导出边界

| 目标 | 导出内容 | 需要注意 |
|---|---|---|
| OpenClash、Nikki、Clashoo（Mihomo） | Mihomo YAML | 导入后仍需目标插件校验配置与日志 |
| Clashoo（sing-box）、Momo | sing-box JSON，默认分流 | Tower 规则方案尚不能等价转成 sing-box 分流；Momo 还需按运行模式调整入站 |
| daede、Honk | 完整 dae 配置（Kenzo 模板） | 导入前确认模板里的接口名与你的设备一致；Honk 不支持 SSR |

## 安装

二进制以 `CGO_ENABLED=0` 静态链接，**不依赖任何 libc 版本**，所以只发布一个压缩包，
不再按发行版分别打包。同一个文件在 Debian、Ubuntu、RHEL、Fedora、Rocky、Arch、
Alpine 上都能直接运行，只要 CPU 架构一致。

从 [Releases](https://github.com/kiligone/tower/releases) 下载对应架构的压缩包：

| 架构 | 文件 |
|---|---|
| x86_64 | `tower_<版本>_x86_64.tar.gz` |
| aarch64 | `tower_<版本>_aarch64.tar.gz` |

需要其它架构时，用 `./deploy/build-archive.sh` 自行交叉编译（`ARCH=armv7l`、`i686` 等）。

```sh
sha256sum -c tower_<版本>_<架构>.tar.gz.sha256
tar xzf tower_<版本>_<架构>.tar.gz
cd tower
sudo ./install.sh
```

压缩包内容：

| 路径 | 说明 |
|---|---|
| `tower` | 静态二进制 |
| `install.sh` | 安装脚本：建用户、装单元、准备数据目录、启用 daemon |
| `rules/` | 37 个内置规则 |
| `systemd/` | 两个单元 |
| `LICENSE`、`README.md` | 许可与说明 |

`install.sh` 把二进制装到 `/usr/local/bin/tower`、数据放到 `/opt/tower`、单元放到
`/etc/systemd/system/`。daemon 默认启用，**Web 控制台不会自动启用**。
可用环境变量调整：`BIN_DIR`、`DATA`。

### 从源码构建压缩包

```sh
./deploy/build-archive.sh                       # 当前架构
ARCH=aarch64 ./deploy/build-archive.sh          # 指定架构
```

### 部署脚本（另一种方式）

```sh
sudo ./deploy/debian-install.sh              # 只装本机 daemon
sudo ENABLE_WEB=1 ./deploy/debian-install.sh # 同时装 Web 控制台
```

脚本会按需安装 Go 工具链、从源码编译、准备数据目录并注册 systemd 服务。
常用环境变量：

| 变量 | 默认值 | 说明 |
|---|---|---|
| `ENABLE_WEB` | `0` | 是否安装 Web 控制台 |
| `WEB_LISTEN` | `0.0.0.0:8443` | 控制台监听地址 |
| `DATA` | `/opt/tower` | 数据目录 |
| `LISTEN` | `127.0.0.1:7443` | daemon 监听地址（**必须**是 loopback） |
| `GO_MIRROR` | 阿里云镜像 | Go 工具链下载地址 |

## Docker

```sh
docker run -d --name tower \
  -p 8443:8443 \
  -v tower-data:/opt/tower \
  ghcr.io/kiligone/tower:latest
```

打开 `https://<本机地址>:8443`，默认账号 `admin` / `password`。

容器里只跑 `tower web`。它不是前端 —— 订阅、节点、规则、导出全在这个进程内，
前端页面也已内嵌在二进制里，宿主机不需要再装任何东西。

| 标签 | 来源 |
|---|---|
| `latest` | `main` 分支 |
| `v1.1.7` 等 | 对应的 git tag |

镜像支持 `linux/amd64` 与 `linux/arm64`。

### 注意事项

- **数据必须挂卷**，否则重建容器会丢订阅、密码和证书。
- 用**命名卷**（`-v tower-data:/opt/tower`）时，Docker 会用镜像里的 37 个内置规则初始化它。
- 用 **bind mount**（`-v /宿主机/路径:/opt/tower`）时，目录属主必须是 `65532`，
  否则服务启动时无法 `chmod` 自己的数据目录：

  ```sh
  sudo chown -R 65532:65532 /宿主机/路径
  ```

- 镜像是 distroless：没有 shell、没有包管理器，`docker exec` 进去只能运行 `tower` 本身。
- 容器以 nonroot（uid `65532`）运行。
- 不要加 `--tmpfs /tmp` 或 `--read-only`：导出功能需要可写的 `/tmp/tower-exports`，
  镜像里已按 uid `65532` 预置好，tmpfs 会把它清空。

## Web 控制台

```sh
sudo systemctl enable --now tower-web
```

打开 `https://<本机地址>:8443`，用默认账号登录：

| 用户名 | 密码 |
|---|---|
| `admin` | `password` |

- 证书为首次启动生成的自签证书，浏览器会提示一次，点「高级 → 继续」即可
- 连续 5 次登录失败会锁定该来源 30 秒
- 会话只存在内存中，12 小时过期或服务重启后需重新登录

> **默认密码可猜**，而控制台能读到订阅凭据与节点密码。正式使用前请修改
> `/opt/tower/web-auth.json`（0600），或设置环境变量：
>
> ```sh
> sudo systemctl edit tower-web
> # [Service]
> # Environment=TOWER_WEB_USER=admin
> # Environment=TOWER_WEB_PASSWORD=<长随机密码>
> ```

## 命令行

后端自带 CLI，Web 控制台调用的也是这些操作：

```sh
tower subscriptions            # 列出订阅
tower refresh                  # 刷新全部订阅
tower nodes                    # 列出节点
tower import --file nodes.txt  # 导入自有节点
tower schemes                  # 列出规则方案
tower preflight_export --target momo
tower export --target openclash > clash.yaml
tower capabilities             # 目标支持矩阵
```

数据目录默认 `/opt/tower`，daemon 端口默认 `127.0.0.1:7443`，均可用 `-data` / `-listen` 覆盖。
daemon 强制只监听 loopback，传入其它地址会直接退出。

## 从源码构建

```sh
cd tower
go test ./...
go vet ./...
go build ./cmd/tower
```

依赖仅 `gopkg.in/yaml.v3`。前端资源通过 `go:embed` 内嵌，无需额外构建步骤。

## 目录结构

| 路径 | 作用 |
|---|---|
| `tower/` | Go 后端：解析、规则、生成、本机订阅服务 |
| `tower/cmd/tower/` | 入口：不带子命令是常驻服务，带子命令是 CLI，`web` 是控制台 |
| `tower/internal/` | api / generator / parser / rules / service / store / model / web / webauth |
| `tower/internal/web/` | Web 控制台：HTTP API 与内嵌前端 |
| `tower/internal/webauth/` | 凭据、会话、登录限流、自签证书 |
| `tower/files/rules/` | 随包内置的规则方案与离线规则 |
| `deploy/` | 压缩包构建脚本、部署脚本与 systemd 单元 |
| `Dockerfile`、`.dockerignore` | 容器镜像构建 |
| `assets/` | logo |

## 数据目录

| 路径 | 权限 | 内容 |
|---|---|---|
| `/opt/tower/` | 0700 `tower:tower` | 数据根目录 |
| `/opt/tower/rules/` | 0755 `root:root` | 内置规则（只读，随包安装） |
| `/opt/tower/rule-cache/` | 0755 `tower:tower` | 远程规则缓存 |
| `/opt/tower/tower.json` | 0600 | 订阅、节点、规则方案 |
| `/opt/tower/local-share.json` | 0600 | 本机订阅快照 |
| `/opt/tower/web-auth.json` | 0600 | Web 控制台凭据 |
| `/opt/tower/web-tls.{crt,key}` | 0644 / 0600 | 自签证书与私钥 |
| `/opt/tower/dae-template-cache/` | 0700 | dae/honk 模板缓存 |
| `/tmp/tower-exports/` | 0700 | 分段导出会话（5 分钟 TTL） |

升级前请备份 `/opt/tower/`。卸载软件包不会删除该目录。

## 已知限制

- **dae / Honk 导出不做设备校验**：本机没有 `/usr/bin/dae` 时，配置照常导出，预检会给出
  一条提示说明未在本机验证。装上 dae 与 `/usr/share/v2ray` DAT 后会自动启用校验。
- **`/daesub/v1/` 端点无数据来源**：上游的 DAE 订阅直通逻辑不可达，属上游遗留问题。
- **dae 官方模板的 `subscription` 块是注释状态**：校验失败且原因恰是缺少该块时，
  导出前会自动取消注释；模板本身无误时不做任何改写。

## 隐私

私有状态位于 `/opt/tower/tower.json`，远程规则缓存位于 `/opt/tower/rule-cache/`。
仓库只提交程序、内嵌前端与公开内置规则，不含真实订阅或节点凭据。

## 上游与致谢

- [kenzok8/openwrt-tower](https://github.com/kenzok8/openwrt-tower) —— 本仓库的直接上游
- [pengchujin/tower](https://github.com/pengchujin/tower) —— 原版「塔台 Tower」

第三方来源与许可见 [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md)。

## 许可证

本项目采用 [MIT 许可证](LICENSE)。上游版权声明保留在 LICENSE 中。
