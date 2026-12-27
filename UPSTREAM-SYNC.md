# 上游同步记录

本仓库是 [kenzok8/openwrt-tower](https://github.com/kenzok8/openwrt-tower) 的 Linux 移植版，与上游**没有共同的 git 历史**，因此不能 merge，只能按补丁内容逐项对照。本文档记录每次同步的基线、对照结果和操作步骤，供下次上游变动时参考。

## 基线

| 项目 | 值 |
|---|---|
| 本仓库移植基线 | `e9130df`（Linux port，2026-12-21） |
| 本仓库当前 tag | `v1.1.8`（发布时打） |
| 上游同步到的版本 | `d7cbaab`（tower 1.1.8，2026-12-26） |
| 上游最新提交（截至同步时） | `a23e42e`（`v2026.12.26-r28`） |

## 本次同步结果

| 上游提交 | 内容 | 处理 |
|---|---|---|
| `e742719` | `parseEndpoint` 去掉尾部 `/` | 已存在，本仓库 `parser/uri.go` 已有 `TrimRight(..., "/")`，无需移植 |
| `d7cbaab` | 导入导出修复（tower 1.1.8），14 个文件 | **已移植**（Go 代码与 3 个新测试文件） |
| `7575261` | 去掉退役邮箱（OpenWrt `Makefile`） | 跳过：不适用，用户确认无需同步 |
| `a23e42e` | OpenWrt `Makefile` 版本号与 `files/tower.init` | 跳过：OpenWrt 打包文件，本仓库不存在 |

上游 `luci-app-tower/`、`docs/`、`README*`、`scripts/` 在基线之后无改动，本仓库的 Web 前端（`tower/internal/web/static/`）无需同步。

### `d7cbaab` 移植的内容

**安全与功能正确性**
- 旧式 VMess 的 `tls-verification` 语义修正：`allowInsecure=1` 跳过校验，`tls-verification=1` 才是校验。此项会改变已有节点的 `skip-cert-verify` 结果。
- Trojan 导出统一用 `sni:` 键（mihomo 对 Trojan 忽略 `servername`）。
- REALITY 缺少公钥时拒绝导入；`security=none` 的 Trojan 拒绝导入。
- userinfo 去掉二次 `percentDecode`，避免破坏含 `%` 的密码。

**导入完整性**
- Trojan / AnyTLS / Hysteria / Hysteria2 的 userinfo 作为单一密钥（支持 `user:pass`）。
- `vmess://uuid@host?…` Xray URL 形式；支持 `encryption`、`alterId`。
- VMess REALITY（URL 形式与 v2rayN JSON 中的 `pbk`、`sid`、`fp`）。
- Clash 列表字段（`alpn`、WireGuard 的 `allowed-ips` / `reserved` / `dns`、`http-opts.path`）。
- Snell 的 ShadowTLS 包装（`obfs-opts` 与 `plugin` 两种写法）。

**导出一致性**
- `exportableTransportHost`：统一 WebSocket / HTTPUpgrade 的 Host 推断（TLS + SNI）。
- `Expressible(target, node)`：预检与导出使用同一套过滤规则，保证 `PlanDigest` 匹配。
- sing-box 与 dae 的过滤下沉到各自编译器内部。
- VMess REALITY 仅 Clash 与 sing-box 接受；`IsVMessURL` 的节点不复用原始链接（daede 不支持）。

## 验证记录

| 项目 | 结果 |
|---|---|
| `go vet ./...`（Go 1.24.4） | 通过 |
| `go test ./...` | 通过（generator、parser、rules、service） |
| `docker build`（多阶段构建） | 成功 |
| 容器启动与 HTTPS 控制台 | 正常，返回 200，37 个内置规则就位 |
| 默认账号登录与只读 API | 正常（`nodes`、`subscriptions`、`schemes`、`capabilities`） |
| 导入 Trojan 与 VMess REALITY 链接 | 成功（`imported: 2`），REALITY 公钥完整保留 |
| OpenClash 导出 | Trojan 输出 `sni: "a.com"`；VMess 输出 `reality-opts.public-key` 与 `short-id` |

**未验证的部分**
- 只测了 OpenClash（Mihomo）导出，Surge、sing-box、dae、Honk 的导出未在容器中测试。
- 没有对真实订阅或真实节点做连通性测试。
- 旧式 VMess `tls-verification` 的修复会改变已有节点的证书校验结果，需要在真实环境中确认。

## 版本号

- `deploy/build-archive.sh` 的默认 `VERSION` 同步为 `1.1.8-1`（对应上游 `PKG_VERSION` 1.1.8、release 1）。
- 发布时 CI 用 tag 覆盖该值，tag `v1.1.8` 对应归档名 `tower_1.1.8-1_<arch>.tar.gz`。

## 已修复的遗留问题

- `Dockerfile` 注释末尾多余的 `.` 已删除（第 50 行）。

## 下次同步的操作步骤

```sh
# 1. 获取上游（一次性）
git clone https://github.com/kenzok8/openwrt-tower /tmp/upstream-openwrt-tower

# 2. 找出基线之后上游改动了 tower/ 的提交
cd /tmp/upstream-openwrt-tower
git log --since="<基线日期>" --format='%h %ad %s' --date=short -- tower

# 3. 逐个导出补丁，检查能否应用到本仓库（注意只针对 tower/internal）
git format-patch -1 <提交> --stdout -- tower > /tmp/upsync/<提交>.patch
cd /workspaces/project/tower
git apply --check --include='tower/internal/*' /tmp/upsync/<提交>.patch

# 4. 对无法直接应用的补丁，逐文件人工对照（本仓库已有改动，直接 apply 通常会失败）

# 5. 验证
export PATH=/usr/local/go/bin:$PATH
cd tower && go vet ./... && go test ./...
docker build -t tower:sync-test ..
```

### 注意事项

- 本仓库与上游的 OpenWrt 专用文件（`Makefile`、`files/tower.init`、`luci-app-tower/`）不存在，相关提交直接跳过。
- 补丁若涉及 `PKG_VERSION` 等版本号，本仓库由用户决定是否同步。
- 每次同步结束后，更新上表"基线"与"本次同步结果"，并将本文档随代码一同提交。
