# 当前产品基线

产品：U60 Pro Companion。当前版本：`v0.2.6-companion`。目标设备：国行 B28 / B31（主实机验收机为 `BD_CNMU5250V1.0.0B31`）。

## 已交付能力

- 原厂固件、热点、管理页、ADB 与增强小屏并存；小屏和网页使用一致的网络、代理、组网、更新与 USB 术语。
- 小屏性能与交互：DRM 影子帧缓冲、圆角抗锯齿查表、1531 素数字形缓存、内容区局部转场、批量 `panel-ubus` 快路径与 0-fork 快照缓存，常规状态采样响应处于百毫秒级；支持滑动翻页与左缘右滑返回。
- 引擎级在线热更：`/data/u60-runtime` 四层正交不可变槽位（L1 规则 / L2 伴侣壳与网页 / L3 核心引擎 / L4 引导垫片）、Ed25519 离线公钥验签、Stable/Canary 双通道、`https://dl.medopl.com` 边缘 Pull-Through 加速（`ETag` 304 + `Range` 206）与 GitHub Release 自动回退、蜂窝智能省流门禁、15 秒健康探针自愈回滚与双代槽位自动 GC。
- Clash/Mihomo：订阅、节点偏好、规则/全局/直连、实际接管诊断；关闭代理会保存开机意图。当前代理覆盖为 IPv4 TCP 与 DNS，普通 UDP 和 IPv6 全量代理不在合同内。
- Tailscale：连接、设备访问、子网转发和出口相关控制按实际状态呈现；身份保留在设备本机。
- Wi-Fi 接力：2.4GHz 与非 DFS 5GHz 上游入口、保存网络、优先级、失败重试、蜂窝回退策略和停止入口。当前实机完整业务证据以 2.4GHz 为主。
- USB 网卡：LAN/AUTO 角色协调与已适配驱动识别；具体网卡、供电和多网卡组合需要分别验收。
- Mac USB 联网：B31 通过中兴原厂 USB owner 提供 ECM＋ADB；无需 Mac 驱动。正式开关位于“网络 → USB 数据线直连”，保存开机意图；启用、关闭、HTTPS、ADB 共存、实体拔插与冷启动自动恢复已通过。
- 安装与维护：设备/固件绑定、升级备份、失败回退、只读诊断；开发设备另有私有局域网密钥 SSH，不随公开包安装；升级前会拒绝仍挂载 Mac USB wrapper 的状态。

## 源码候选能力

[eSIM](ESIM.md) 已接入网页、小屏和现有交付链，范围是国行 B31 的 SIM 卡槽中的 9eSIM、5ber、eSTK.me 等可插拔 eUICC，没有品牌白名单；小屏提供按配置管理、重命名、删除、下载和通知入口，网页提供二维码与长输入辅助；优先用用户现有 eSTK.me 验收。不属于上文公开版本的已交付实机能力，真实读卡、切换与运营商下载仍需设备验收。

## 尚未闭合的证据

这些项目没有被模拟结果冒充完成：

- 5GHz 上游连接后的手机热点完整业务；第二台设备首装；Windows 安装；
- 所有常见 USB 网卡、扩展坞、供电方向和多网卡组合；
- 长时间运行、整夜待机、完整充放电周期和长期功耗；
- 普通 UDP、IPv6 全量代理、企业 Wi-Fi、DFS/6GHz、门户认证等未承诺能力。

## 验收与维护入口

- 安装：[INSTALL.md](INSTALL.md)
- 使用：[USAGE.md](USAGE.md)
- 在线热更与多版本槽位：[ONLINE-UPDATE.md](ONLINE-UPDATE.md)
- 设备证据：[VALIDATION.md](VALIDATION.md)
- Mac USB：[MACOS-RNDIS.md](MACOS-RNDIS.md)
- 恢复：[RECOVERY.md](RECOVERY.md)
- 目标与范围：[PLAN.md](PLAN.md)

README 只保留用户安装入口；当前事实以本页和主题文档为准。
