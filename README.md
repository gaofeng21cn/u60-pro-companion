<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/branding/u60-pro-companion-logo-dark.webp" />
    <source media="(prefers-color-scheme: light)" srcset="assets/branding/u60-pro-companion-logo.webp" />
    <img src="assets/branding/u60-pro-companion-logo.webp" alt="U60 Pro Companion logo" width="132" decoding="async" />
  </picture>
</p>

<p align="center"><a href="./README.en.md">English</a> | <strong>中文</strong></p>

<h1 align="center">U60 Pro Companion</h1>

**U60 Pro Companion** 是专为中兴 U60 Pro（MU5250 国行 B28 / B31）打造的**免刷机伴侣系统**——不改动原厂只读分区、保留原厂网页与 ADB 入口，同时把原厂质感的 320×480 小屏控制中心、融合原厂后台的增强网页、Clash/Mihomo 代理、Tailscale 组网、双频 Wi-Fi 接力、eSIM 管理、Mac USB 免驱联网以及**签名的多版本槽位在线热更**整合成一套完整的随身路由体验。

> 当前源码与在线通道版本：**`v0.2.6`**（详见 [发行页](https://github.com/gaofeng21cn/u60-pro-companion/releases) 与 [更新记录](docs/CHANGELOG.md)）。本项目在多个开源项目基础上独立演进与维护，安装包、文档与设备端控制器由本仓库统一构建与签发。

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/branding/u60-pro-companion-overview-dark.webp" />
    <source media="(prefers-color-scheme: light)" srcset="assets/branding/u60-pro-companion-overview.webp" />
    <img src="assets/branding/u60-pro-companion-overview.webp" alt="U60 Pro Companion 免刷机随身路由伴侣架构总览" width="100%" decoding="async" loading="lazy" />
  </picture>
</p>

---

## 核心优势：为什么选择 U60 Pro Companion

- **不刷机、随时零成本回原厂**：完全运行于可写 `/data` 分区，原厂 `/rom` / 只读系统分区与原始网页只读基线零修改。双击电源键可在增强 UI 与原厂 UI 间秒切；永久恢复基线始终保留在 `/data/u60-install-backups/`，一键还原原厂启动状态。
- **一次 USB 首装，此后无线在线热更**：建立 `/data/u60-runtime` 四层正交不可变槽位（L1 规则包 / L2 伴侣壳与网页约 4 MiB / L3 核心引擎 / L4 引导垫片），由设备端使用内嵌 Ed25519 公钥离线验签。日常热更伴侣或规则时**不断热点、不断代理、不断 Mac USB**，通过 `https://dl.medopl.com` 边缘节点加速（支持 `ETag` 304 零流量比对与 `Range` 206 断点续传）并自动以 GitHub Release 兜底；切换后 15 秒健康探针失败即原子回滚并隔离异常版本。
- **原生低开销小屏与融合网页体验**：小屏采用 C 原生 DRM 影子帧缓冲、圆角抗锯齿查表、`1531` 字形缓存与局部内容区转场，单次批量 `ubus` 读取耗时收敛至亚秒级；增强网页直接注入原厂 `http://192.168.0.1/`，沿用原厂管理密码（无第二套密码），伴侣重启时前端退避探测自动平滑重连。
- **真正完整的一机出行路由方案**：集成了带**实际规则接管自检**的 Clash/Mihomo、Tailscale 跨网互联、2.4G/非 DFS 5G 双频 Wi-Fi 上游接力（最多保存 8 个上游与防断网蜂窝回退控制）、国行 B31 免驱 Mac USB ECM＋ADB、SIM 卡槽可插拔 eSIM 管理、独立 SIM 套餐周期账本以及移动终端认证保持。
- **严格的隐私与空间自律**：公开归档零包含任何中兴原厂私有文件（安装或热更时在设备本机基于只读基线动态合成网页）；订阅链接、Wi-Fi 密码、Tailscale 身份、IMEI 均只留本机受限目录；`/data/u60-panel` 维持真实 `0700` 目录满足 `O_NOFOLLOW` 账本防护；USB 升级通过后自动清理临时 `/data/u60-upgrade-backups`，在线槽位固定保留两代并自动 GC，杜绝 `/data` 分区膨胀。

---

## 界面预览

小屏提供“深色”与“浅色”两套统一布局的主题，锁屏、总览、网络、代理、组网、设置以及系统更新交互与原厂手感保持一致；双击电源键随时切回原厂界面。

![小屏总览与设置](release-assets/xiaohongshu/home-settings.webp)

![小屏总览](release-assets/xiaohongshu/overview.webp)

![小屏设置与主题](release-assets/xiaohongshu/settings.webp)

![eSIM 网页管理](release-assets/xiaohongshu/esim-web.webp)

---

## 核心能力矩阵

| 能力 | 当前状态与细节 |
| --- | --- |
| **320×480 小屏控制中心** | 唤醒先进入锁屏，轻触解锁；总览、网络、代理、组网、设置、系统更新、套餐台账与 eSIM 入口；支持滑动翻页、左缘右滑返回、44px+ 触控热区、DRM 影子帧缓冲与 1531 字形缓存 |
| **融合网页增强中心** | 直接融入原厂 `192.168.0.1` 侧栏末尾「增强功能」，涵盖总览、网络、代理、组网、电源、工具（更新与诊断）、eSIM 七个视图，热更重启后前端自动退避重连 |
| **引擎级在线热更与回退** | 四层槽位（L1/L2/L3/L4）、Ed25519 公钥验签、Stable/Canary 双通道、`dl.medopl.com` 边缘拉流 + Mihomo/GitHub Release 三路回退、蜂窝智能省流门禁、15 秒健康探针失败自动回滚 |
| **Clash / Mihomo 代理** | 支持 proxy-provider 订阅、收藏/最近节点（跨屏共享）、`url-test` 自动选择、规则/全局/直连与一键「代理覆盖自检」（核对实际 IPv4 TCP 与 DNS 转发规则）；B31 首次配置默认内置 DIRECT NTP 校时 |
| **Tailscale 组网** | 登录管理、设备列表、子网转发与出口节点管理，本机身份随安装与在线升级/回退完整保留 |
| **Wi-Fi 上游接力** | 支持 2.4GHz 与非 DFS 5GHz 上游（最多保存 8 个），保留热点并发、优先级重连、独立互联网连通探测与可选「禁止蜂窝回退」 |
| **Mac USB 免驱直连** | 国行 B31 通过原厂 ECM＋ADB 提供数据线免驱联网，保留 ADB 调试共存与冷启动恢复 |
| **eSIM 与移动终端认证** | 读取与管理 SIM 卡槽内 9eSIM、5ber、eSTK.me 等可插拔 eUICC（下载/切换/改名/删除/发通知）；为内置移动 SIM 提供终端上网认证状态保持 |
| **独立套餐流量台账** | 按活动 SIM 卡槽、固定周期天数、额度与到期日估算本地蜂窝用量，不自动覆写原厂套餐页面数据 |

---

## 使用办法

### 第一步：首次安装或切入在线热更架构（通过 USB ADB）

1. **前置准备**：
   - 使用 USB 数据线将 U60 Pro 连接电脑，启用 root ADB，电脑安装 Python 3 与 Google 官方 Android Platform Tools（`adb`）。
   - 确认当前固件为受支持的国行 B28 或 B31（参见下表）。
2. **获取发布归档或从源码构建**：
   - 方式 A：前往 [GitHub Releases](https://github.com/gaofeng21cn/u60-pro-companion/releases) 下载对应版本的完整归档 `.tar.gz` 与 `SHA256SUMS.txt` 并校验解压。
   - 方式 B：也可以直接让你的 Agent 阅读 [安装说明](docs/INSTALL.md) 协助准备；或按下方「从源码构建」在本地生成 `dist/u60-pro-enhanced-v0.2.6/`。
   - GitHub Releases 上 `v0.2.6` 的两个归档解压后均得到 `u60-pro-enhanced-v0.2.6-companion/`。
3. **生成本机专属安装目录并部署**：

```sh
# 1. 进入解压或构建后的发布目录，生成绑定当前设备的私有目录 u60-prepared-private
cd u60-pro-enhanced-v0.2.6-companion  # 如从当前源码构建，进入 dist/u60-pro-enhanced-v0.2.6
adb devices
# 若设备此前已挂载过增强网页，请先执行一次：adb shell '/etc/init.d/u60-web stop'
python3 prepare.py
# 若刚才停止过增强网页，生成完成后立即恢复：adb shell '/etc/init.d/u60-web start'

# 2. 进入生成的私有目录执行部署
cd ../u60-prepared-private
```

- **首次安装设备的设备**：
  ```sh
  python3 deploy-from-computer.py check
  python3 deploy-from-computer.py install
  python3 deploy-from-computer.py start
  ```
- **已经安装过早期版本（如 `v0.2.2` 及以前无在线热更基线）的设备**：
  ```sh
  python3 deploy-from-computer.py upgrade-check
  python3 deploy-from-computer.py upgrade
  ```
  > 原地升级只替换系统程序与网页资源，完整保留 Clash 配置、订阅、收藏节点、Tailscale 身份与本机偏好；验收通过后会自动清理临时升级备份释放空间。

### 第二步：日常操作方式

- **320×480 小屏控制中心**
  - **按键**：轻触唤醒锁屏解锁；单击电源键息屏/亮屏；**双击电源键**在增强界面与原厂界面间切换；长按调出电源菜单。
  - **手势与交互**：底栏 5 项切换栏目；列表与节点支持滑动浏览，详情页与选择页**左缘右滑返回上级**；有可用热更时底栏与「设置 → 系统更新」卡片会显示亮青角标与数量提示。
- **原厂融合网页**
  - 连接 U60 Pro Wi-Fi 或 USB 网卡后，浏览器打开原厂管理地址 `http://192.168.0.1/`，用你的原厂管理员密码登录，点击左侧栏末尾**「增强功能」**进入总览、网络、代理、组网、电源、工具与 eSIM。
- **初始化代理与组网（按需执行一次）**
  - 登录设备配置自己的 Clash 订阅或 Tailscale 账号（升级过程绝不触碰这些个人凭据）：
    ```sh
    adb shell sh /data/u60-panel/setup-clash.sh       # 在本机生成随机 API 密钥并初始化配置
    adb shell sh /data/u60-panel/setup-tailscale.sh   # 启动 Tailscale 并输出本机登录链接
    ```

### 第三步：后续无线在线热更与一键回退

切入 `v0.2.5+` 多版本槽位架构后，日常升级不再需要连接电脑：

1. **小屏端**：进入「**设置 → 系统更新**」→ 点「**检查通道更新**」→ 核验签名与更新大小后点「**一键引擎热更**」。可在「快捷镜像源」一键选用 `OPL 香港边缘镜像 (dl.medopl.com)`（默认已预设），或在「引擎槽与回滚」查看 5 个槽位详情及一键切回上一版本。
2. **网页端**：进入「**增强功能 → 工具**」，支持检查通道更新、一键填入香港边缘镜像、切换 `Stable 稳定通道` / `Canary 先行通道`、设置蜂窝流量策略（智能省流 / 仅 Wi-Fi 自动 / 仅手动确认）、单槽或全量热更与回滚、以及导出用于晋升正式版的 `qualification.json` 回执。

---

## 适配设备与文档导航

| 固件版本 | 设备标识（`wa_inner_version`） | Linux 内核 |
| --- | --- | --- |
| 国行 B28 | `BD_FLYMODEMMU5250V1.0.0B28` | `5.15.185-perf` |
| 国行 B31 | `BD_CNMU5250V1.0.0B31` | `5.15.194-perf` |

- 完整文档总入口：[文档导航](docs/README.md) · [当前产品基线](docs/BASELINE.md) · [验证范围与风险](docs/VALIDATION.md)
- 安装与日常使用：[安装与首次配置](docs/INSTALL.md) · [日常使用指南](docs/USAGE.md) · [在线更新与多版本槽位](docs/ONLINE-UPDATE.md) · [恢复与空间清理](docs/RECOVERY.md)
- 专题能力说明：[Wi-Fi 接力](docs/WIFI-RELAY.md) · [Mac USB 直连](docs/MACOS-RNDIS.md) · [eSIM 管理](docs/ESIM.md) · [网络诊断](docs/NETWORK-DIAGNOSTICS.md) · [Agent 只读接入](docs/AGENT.md)

---

## 从源码构建与发布

主线每次合入通过 GitHub Actions 主机回归（`ci.yml`）；发布构建依赖 **Zig 0.14.1**（0.16/0.17 不受支持）、Go 1.26+、Python 3、Rust 1.87+（含 `aarch64-unknown-linux-musl` target）、C 编译器和 Node.js：

```sh
ZIG=/path/to/zig-0.14.1/zig sh scripts/build.sh
sh scripts/test.sh
python3 scripts/package.py
```

默认生成完整发行包 `dist/u60-pro-enhanced-v0.2.6/` 及同名 `.tar.gz`。维护者可通过 [scripts/publish-channel.py](scripts/publish-channel.py) 配合仓库外受保护的 Ed25519 私钥，一键完成 Canary 签名发布至 GitHub Release、真机回执校验（[scripts/verify-release-qualification.py](scripts/verify-release-qualification.py)）与 `Stable` 通道晋升，详见 [自动候选与正式发布](docs/RELEASE.md) 与 [在线更新规范](docs/ONLINE-UPDATE.md)。

---

## 来源与许可

项目早期从 [defilippisprafka-netizen/u60-pro-enhanced](https://github.com/defilippisprafka-netizen/u60-pro-enhanced) fork，随后独立重构与完善了小屏交互与渲染管线、原厂网页增强、多版本槽位在线热更、移动终端认证保持、Clash/Mihomo、Tailscale、eSIM、Mac USB 与套餐台账，并吸收了多个 GitHub 开源项目的经验。详情见 [开源吸收对照](docs/UPSTREAM-LEARNING.md)、[LICENSE](LICENSE) 与 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
