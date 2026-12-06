# 引擎级在线自动更新与多版本槽位规范（SSOT）

Owner: `u60-pro-companion`
Schema: `u60_signed_channel_manifest.v1` / `u60_channel_manifest.v1`
Runtime Root: `/data/u60-runtime`

本文定义 U60 Pro Companion 对标 OPL 三速四通道模型的**引擎级在线热更体系**。在不刷机、不改动原厂只读分区、不导出任何本机隐私凭据的前提下，将原本依赖电脑 USB ADB 的重型整包升级演进为**设备端离线公钥验签 + 四层正交不可变槽位 + 双通道（`Stable` / `Canary`）原子晋升 + 15 秒健康回读自愈回滚**。

## 1. 四层正交更新平面

90% 以上的日常迭代（小屏 UI、控制器逻辑、网页增强、eSIM 交互与分流规则）无需重复下载几十 MB 的 `mihomo` / `tailscaled` 核心，也不会中断当前热点、代理或 Mac USB 联网：

| 层级 | 分发对象 | 受管槽位路径 | 典型体积 | 生效与保护机制 |
| --- | --- | --- | --- | --- |
| **L1 规则数据层** | GeoSite / GeoIP `.mrs` 规则集 | `/data/u60-runtime/rules/versions/<ver>/` | `0.2–2 MiB` | SHA-256 校验落盘后切换 `rules/current`，调用 Mihomo `/providers/rules/*` 零断连热刷 |
| **L2 伴侣壳与网页层** | `u60-panel`、`panel-*`、`u60-esim`、控制脚本与增强网页 | `/data/u60-runtime/companion/versions/<ver>/` | `2–5 MiB` | 本机校验原厂只读网页指纹并注入动态缓存戳，原子切换 `companion/current` 软链，重刷网页 overlay 与小屏；**不断热点、不断代理、不断 Mac USB** |
| **L3 核心引擎层** | `mihomo`、`tailscale` + `tailscaled`、`lpac` | `/data/u60-runtime/engines/<id>/versions/<ver>/` | `15–35 MiB` | 仅在上游引擎版本变更时按需拉取；避开活跃 eSIM 写卡锁，在空闲窗口平滑停启核心并验证 API 与转发覆盖 |
| **L4 引导薄垫片层** | `/etc/rc.local` 锚点与 `/etc/init.d/u60-*` | `boot_shim.boot_fingerprint` | `< 20 KiB` | 首装写入稳定软链入口；`boot_fingerprint` 未变化时 `0 B` 等价跳过 |

## 2. `/data/u60-runtime` 标准化槽位与目录兼容边界

为保证 `panel-ledger.h` 与 `panel-charge.h` 对 `/data/u60-panel` 目录 `O_DIRECTORY | O_NOFOLLOW` 的强安全约束，所有既有数据目录（`/data/u60-panel`、`/data/u60-clash`、`/data/tailscale`、`/data/u60-web`）**保持真实目录身份（`0700` / `0755`）存放用户私有状态**，仅将可执行程序与静态资产通过间接软链指向 `/data/u60-runtime/*/current`：

```text
/data/u60-runtime/
├── companion/
│   ├── versions/<ver>/{bin,scripts,web-extension,web-public,clash-ui,slot-receipt.json}
│   ├── current -> versions/<ver>
│   └── previous -> versions/<old_ver>
├── engines/
│   ├── mihomo/{versions/<ver>/bin/mihomo, current, previous}
│   ├── tailscale/{versions/<ver>/bin/{tailscale,tailscaled}, current, previous}
│   └── lpac/{versions/<ver>/bin/lpac, current, previous}
├── rules/
│   └── {versions/<ver>/*.mrs, current, previous}
├── cache/                 # ETag 缓存与 HTTP Range 断点续传 .part 文件
├── staging/               # 解压、原厂网页补丁合成与二进制烟测隔离区
└── state/
    ├── config.json        # channel (stable|canary), policy (smart|wifi_only|manual), mirror_base
    ├── update-state.json  # 最近检查快照、待装组件清单、上次升级与回滚记录
    └── quarantined.json   # 健康检查失败自动隔离的版本摘要（拒绝死循环重下）
```

存量通过 USB ADB 首装的直铺式设备在首次执行在线更新检查或应用时，会自动将现有已验签文件无损播种（Seed Bootstrap）进 `versions/<installed>/` 基线槽并建立间接软链，用户无需重装。

## 3. 通道清单签名与多源韧性下载协议

1. **Ed25519 离线签名校验**：
   - 清单外层采用 `u60_signed_channel_manifest.v1`（Schema 见 `packaging/channel-manifest.schema.json`），签名原文固定为域分隔前缀 `"u60-channel-manifest-v1:"` 拼接 `payload` 的规范化 UTF-8 JSON（递归字典序键排序、紧凑分隔符、无 HTML 转义）。
   - 设备端 Go 控制器内置可信公钥（`packaging/update-trust-roots.json`），必须依次通过 **Ed25519 验签 → `payload_sha256` 校验 → 固件型号与内核匹配（B28 / B31）→ `min_boot_abi` 兼容检查 → 单包 SHA-256 校验** 后才允许入槽。
2. **三路下载回退与断点续传**：
   - **L1 香港边缘缓存节点（默认首选）**：由统一的声明式回源缓存服务（`dl.medopl.com` / `opl-dl-cache`）按需从 GitHub Release 真源及上游官方源拉取并缓存 `/u60/channels/{stable,canary}/manifest.json`、首方槽位及 L1/L3 载荷，支持 `ETag` / `If-None-Match` 304 零流量轮询与 `.part` 文件 HTTP `Range` 断点续传；香港节点不持有任何静态发布真源。
   - **L2 本机 Mihomo 代理通道**：边缘镜像不可达且本机 Mihomo 核心在线时，自动经本机代理拉取 `fallback_urls`。
   - **L3 上游官方源直连与本地离线包导入**：最终回退直连上游发布源，或从 `/data/u60-packages/` 导入预置离线包。
3. **原厂只读网页本机合成**：
   - `web/factory/mount.sh` 在挂载 overlay 前先将原始 `/usr/zte_web/web` 只读绑定留存于 `/tmp/u60-stock-web`（并兼容 `/rom/usr/zte_web/web`）。更新 L2 伴侣槽时，设备端直接读取本机原厂网页、校验 `factory-web{-B31,}.sha256` 指纹，并在本机生成带 `?u60=<version>` 缓存戳的 `web-public/`，公开分发包始终零字节包含中兴原厂文件。

## 4. 随身路由蜂窝计量保护与自愈回滚

- **三档流量策略**：
  - `smart`（**智能省流，默认**）：Wi-Fi 接力或有线 WAN 下自动预下载并空闲热切；蜂窝网络下仅允许小体积 L1 规则与 L2 伴侣更新（`<= 8 MiB`），大于 `10 MiB` 的 L3 核心引擎包仅提示版本与精确体积，须用户在小屏或网页确认后下载。
  - `wifi_only`（**仅 Wi-Fi 接力自动更新**）：蜂窝网络下只做 KB 级清单检查，不自动下载任何载荷。
  - `manual`（**仅手动确认**）：仅检查并展示可用更新，所有下载与应用均由用户手动触发。
- **15 秒三级健康探针与自动回滚**：
  - L2 伴侣槽切换后立即验证：`panel-control` `state` JSON 正常响应、`panel-web` 服务存活、小屏守护进程正常刷新；L3 引擎槽切换后验证核心 `--version` API 及 `network-profile.sh verify` 转发规则。
  - 任一探针失败，立即将对应槽位的 `current` 软链原子切回 `previous`，恢复服务并将失败的 `<component>@<version>` 记入 `quarantined.json`，同时固定执行两代槽位 GC（仅保留 `current` 与 `previous`），彻底杜绝 `/data` 分区写满。
- **无线实机验收回执导出**：
  - 订阅 `Canary` 通道的测试机在完成在线更新与健康自检后，可直接通过 `update.qualification` 导出不含 IMEI、IP 或配置隐私的 `u60.device-release-qualification.v1` 回执，供 `promote-release.yml` 原子晋升 `Stable` 通道指针。

## 5. 发布、签名与真源同步命令

```sh
# 1. 初始化或轮换离线签名密钥对（私钥保存在仓库外受保护路径，公钥写入 packaging/update-trust-roots.json）
python3 scripts/build-channel-manifest.py --init-key <PRIVATE_KEY_FILE>

# 2. 签发 Canary 清单、导出 candidate.json、将清单与首方槽位同步至 GitHub Release 真源并从边缘节点探活（L1/L3 三方引擎由 dl.medopl.com 按需回源）
python3 scripts/publish-channel.py \
  --mode canary \
  --signing-key <PRIVATE_KEY_FILE> \
  --public-archive dist/u60-pro-enhanced-v0.2.6-companion.tar.gz \
  --github-repo gaofeng21cn/u60-pro-companion \
  --channel-release-tag u60-channel-assets \
  --verify-base-url https://dl.medopl.com

# 3. 凭 Canary 真机导出的 qualification.json 强绑定核验并一键晋升 Stable 通道上线
python3 scripts/publish-channel.py \
  --mode promote \
  --canary-manifest dist/channel/manifest-canary.json \
  --signing-key <PRIVATE_KEY_FILE> \
  --candidate-dir dist \
  --qualification <QUALIFICATION_JSON> \
  --github-repo gaofeng21cn/u60-pro-companion \
  --channel-release-tag u60-channel-assets \
  --verify-base-url https://dl.medopl.com
```

默认香港边缘镜像基址为 `https://dl.medopl.com`（统一 pull-through 回源服务，提供 `/u60/channels/{canary,stable}/manifest.json` `ETag`/`304` 轮询与 `/u60/{companion,engines,rules}/...` HTTP `Range` 断点续传）。
