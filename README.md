# sout - s-ui 动态家宽出口与单端口多用户分流插件

<p align="center">
  <b>基于 VPN Gate 的全球动态公共家宽出口池 · s-ui (sing-box) 深度适配插件</b>
</p>

---
## 一键安装

统一使用 `install.sh` 入口，脚本会自动识别 **Linux (`amd64`/`arm64`)** 与 **FreeBSD/amd64（非 root）** 环境，拉取对应平台的预编译包并进入一致的交互式引导：

**Linux 服务器（Ubuntu / Debian / CentOS / Alpine 等）：**

```bash
bash <(curl -fsSL https://raw.githubusercontent.com/ustdbus/sout/main/install.sh)
```

**FreeBSD / amd64（非 root 环境，兼容无 `bash` 的原生 `/bin/sh`）：**

```sh
curl -fsSL https://raw.githubusercontent.com/ustdbus/sout/main/install.sh -o /tmp/install.sh && sh /tmp/install.sh
```

> 若系统未安装 `curl`，可直接使用 FreeBSD 原生 `fetch`：
> ```sh
> fetch -o /tmp/install.sh https://raw.githubusercontent.com/ustdbus/sout/main/install.sh && sh /tmp/install.sh
> ```
> 安装引导在选择内嵌 `sing-box` 后端（FreeBSD 自动选择）时，会统一询问是否启用 **动态回环端口配置 (`127.0.0.1:0`)**（回车默认 `N`，输入 `Y` 启用；内部端口紧张的机器如 Serv00 建议开启）。

---

## FreeBSD / amd64 非 root 部署指南

sout 原生支持 **FreeBSD/amd64 非 root 环境**（无需 systemd/OpenRC，无需 sudo/root 权限）：

- **零 root 依赖**：所有二进制、配置与运行日志统一保存在 `$HOME/sout`（可通过 `-dir` 或 `SOUT_DIR` 自定义），不触碰 `/etc`、`/var`、`/usr/local`。
- **动态回环端口与内嵌隧道**：
  - 安装引导默认 `N`（固定端口，Web 默认 `43322`、网关回源默认 `8081`，可按需填写预留端口）；输入 `Y`（或传 `--dynamic-loopback`）即启用动态回环端口，Web 面板（反代/隧道模式下）与 `vless-argo` 节点自动绑定 `127.0.0.1:0`（实际端口写入 `$HOME/sout/web.port`），不占用固定端口额度；
  - 启用后也可随时在 Web 面板右上角 **「⚙ 设置」→「动态回环端口配置」** 中一键开启或关闭，统一联动 Web 面板与 `vless-argo` 节点；
  - 配合内嵌 Cloudflare Tunnel（免费临时隧道或固定隧道）即可完成面板访问、订阅导出与 `vless-argo` 穿透。
- **离线 / 本地二进制安装**：
  ```sh
  sh install-freebsd.sh --bin /path/to/sout-server --dynamic-loopback --quick-tunnel
  ```

### FreeBSD 常用运维命令

```sh
$HOME/sout/sout.sh               # 打开交互式运维菜单
$HOME/sout/sout.sh start         # 后台启动（nohup + PID 管理，日志写入 $HOME/sout/sout.log）
$HOME/sout/sout.sh stop          # 优雅停止服务
$HOME/sout/sout.sh restart       # 重启服务
$HOME/sout/sout.sh status        # 查看运行状态、PID、内存与端口
$HOME/sout/sout.sh info          # 查看面板口令、访问路径、实际端口与隧道/订阅链接
$HOME/sout/sout.sh logs -f       # 实时查看运行日志
$HOME/sout/sout.sh tunnel quick  # 一键开启免费临时隧道（亦支持 tunnel 交互配置固定隧道 / tunnel off 关闭）
$HOME/sout/sout.sh update        # 从 GitHub Release 更新 sout-freebsd-amd64.tar.gz
$HOME/sout/sout.sh uninstall     # 一键干净卸载（停进程并清理 $HOME/sout 目录）
```

> FreeBSD 默认启用 256MB 低内存软上限保护；如需自定义，可在 `$HOME/sout/sout.env` 中设置 `SOUT_MEM_LIMIT_MB`（或安装时传 `--mem-limit 128`）。如部署在端口或进程受限的托管环境，用户可按需自行指定已开放端口或配置保活。

---

## 系统配置要求与超低内存调优

sout 针对超小内存 VPS 与轻量容器（如 Alpine、Debian 极限环境）进行了深度工程自适应优化：

| 资源项 | 最低要求 | 推荐配置 | 实测说明 |
| :--- | :--- | :--- | :--- |
| **物理内存** | **125 MB** | 256 MB+ | 实测在 125MB/128MB Alpine (无 Swap) 及 Debian 下稳定运行，不触发 OOM |
| **磁盘空间** | **512 MB** | 1 GB+ | 包含基础运行时、sing-box 内核、内置轻量网关、Cloudflare 隧道代理与证书缓存，实机系统总占用仅约 266MB (占 512MB 磁盘的 49%) |
| **系统架构** | amd64 / arm64 | amd64 / arm64 | 支持主流 Linux 发行版（Alpine、Debian、Ubuntu、CentOS 等） |
| **初始化系统** | OpenRC / systemd | OpenRC / systemd | 自动识别服务管理与守护进程规范 |

### 🚀「CPU + 内存」自适应调优机制
- **动态探测与平滑限额**：启动时自动读取 `/proc/meminfo` 与 cgroup v1/v2 物理限额，取两者真实有效最小值。
- **超低内存实例 (<= 128MB / 125MB)**：
  - 自动设定 Go 堆软限制（`sout-server` 含内嵌 sing-box 引擎为 `25MB`、系统 `sing-box` / `cloudflared` 各为 `35MB`）；
  - 自动启用垃圾回收 `GOGC=70`（超低内存优化），仅在堆超过软限制时才提高回收频次，兼顾 CPU 开销与内存安全。
- **低内存实例 (<= 180MB)**：
  - 与上一档同为阿尔法安全模式；`GOMEMLIMIT` 25MB、`GOGC=70`，并限制 journald 占用、降低 `vm.swappiness`。


## 核心特性

- 🌟 **sing-box 原生 Cloudflare 隧道融合 (v4.3.0)**：
  - 深度融合 sing-box 内置 `cloudflared` inbound 引擎，彻底淘汰独立官方守护进程，系统精简为双进程（`sout-server` + `sing-box`）；
  - 结合内置轻量网关实现单域名 URL Path 智能拆分（`/` 伪装页、`/sout.../` 面板、`/sout.../sub` 订阅、`/vlws...` 节点）；
  - 物理常驻内存暴降 30MB+，128MB 极限 VPS 实测可用空闲内存突破 74%！
- 🎯 **s-ui / sing-box 原生双模适配**：专为 `sing-box` 与 `s-ui` 面板深度定制，直接对接底层路由引擎，配置秒级热重载。
- ⚡ **单端口多用户智能分流（0 额外端口占用）**：
  - 彻底废除多端口克隆机制，所有家宽分流与原生直连节点 100% 共享母机入站端口（如 REALITY、VMess-WS 等）。
  - 分流节点与母节点完全共用网络传输参数
- 🛠️ **极简终端运维命令**：
  - 在终端输入 `sout` 即可呼出交互式控制台，支持管理端口与监听地址、口令、路径重置、Cloudflare 隧道配置、检查更新及一键干净卸载。

---

## 面板界面与使用指南

<p align="center">
  <img src="assets/preview.png" alt="sout 面板预览" width="100%">
</p>

### 1. 顶部状态与全量订阅导出
* **`s-ui 已连接`**：当系统自动检测并成功对接本地 s-ui 面板后，顶部会显示绿色连接徽章。
* **`导出全部链接`**：点击可一键直达 `/sub` 专属订阅接口。支持 Base64 / 纯文本自适应导出**全部母机直连节点与已添加的家宽分流节点**，可直接导入各类代理客户端。
* **`⚙ 设置`**：支持动态修改访问口令、访问路径、**动态回环端口配置 (`127.0.0.1:0`)**、管理端口、监听地址（支持一键绑定 `127.0.0.1`）以及反向代理自定义面板 URL。

---

### 2. 模块一：VPN Gate 出口隧道池
* **功能说明**：在此模块拉取并管理用于出站的全球公共家宽出口。
* **新建出口**：点击 **`+ 新建国家/地区出口`**，选择目标国家/地区（如日本、香港、美国、韩国、新加坡等或不限地区），系统会自动筛选高带宽、低延迟的优质家宽节点并在后台建立高速家宽出口与本地 SOCKS5 转发。
* **实时监控与管理**：每个出口均实时显示公网出口 IP、延迟（ms）、带宽（Mbps）及 SOCKS5 转发端口；支持一键测速刷新或删除。

---

### 3. 模块二：s-ui 节点与分流管理（核心特色）
* **自动同步入站**：面板会自动读取 s-ui 中现有的所有直连入站（如 VLESS-HK、TUIC-HK、VMess-WS-CDN 等）。
* **一键添加家宽分流（单端口多用户）**：
  1. 在任一母节点右侧点击 **`+ 添加出口分流`**；
  2. 选择上方已就绪的家宽出口（如 `日本家宽`）；
  3. 系统会自动在 s-ui 该入站下派生一个分流用户，并自动向 sing-box 下发 `auth_user` 路由规则，**无需占用任何新的端口，完全共用母节点的端口与所有网络传输配置**。
* **一键复制与使用**：
  * 点击直连节点的 **`复制链接`**，即可复制直连（香港母机）的节点链接；
  * 点击分流节点的 **`复制链接`**，即可复制自动分流至指定家宽出口的专属节点链接。

---

## 快捷管理

安装完成后，在终端直接输入 `sout` 即可呼出交互式控制台：

```bash
sout
```

### 终端控制台菜单预览
```text
========================================
  sout - 动态家宽出口插件 (VPN Gate) 
========================================
  程序版本:    v4.3.7
  服务状态:    active
  后端对接:    sing-box-v1.14.2(active)
  反代模式:    Cloudflare 隧道连接与轻量流量分流 (active)
  隧道服务:    127.0.0.1:8081 (active)
  管理面板:    https://sout.example.com/sout8978ee63/
  访问口令:    5d07dae1d1f0b49309
  核心配置:    /etc/sing-box/config.json
  订阅链接:    https://sout.example.com/sout8978ee63/sub=5d07dae1d1f0b49309
  sout 唤起命令: sout
----------------------------------------
   1) 启动/重启服务     2) 停止服务
   3) 查看运行日志      4) 重置访问口令
   5) 重置访问路径      6) 面板 URL 设置
   7) SSL / HTTPS 设置  8) 监听地址和端口
   9) 隧道/轻量网关分流 10) 申请 Cloudflare SSL 证书
  11) 创建 TUIC/Hysteria2 节点
  12) 检查/更新版本    13) 卸载
   0) 退出脚本
----------------------------------------
```

---

## 卸载与清理

如需卸载，在终端输入 `sout` 选择 `13`，或执行：

```bash
sout uninstall
```
> 卸载提供清晰选项：1) 仅卸载 sout（清理分流规则，恢复内核/面板纯净状态）；2) 仅卸载底层面板；3) 全部彻底卸载。卸载程序会自动恢复系统与网络环境的原始纯净状态。

---

## 开源协议与鸣谢

> 本项目基于开源项目 [byJoey/fanout](https://github.com/byJoey/fanout) 进行了深度重构与二次开发。

- 上游原作者：[byJoey/fanout](https://github.com/byJoey/fanout)
- 二次开发：[ustdbus/sout](https://github.com/ustdbus/sout)
