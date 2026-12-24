#!/bin/sh
# sout - FreeBSD/amd64 非 root 轻量安装与运维脚本生成器
# 兼容 FreeBSD 原生 /bin/sh，无任何 root / sudo / GNU 工具依赖
set -e

REPO="${REPO:-ustdbus/sout}"
WORK_DIR="${SOUT_DIR:-$HOME/sout}"
WEB_PORT="${SOUT_WEB_PORT:-}"
WEB_PORT_EXPLICIT=0
[ -n "$WEB_PORT" ] && WEB_PORT_EXPLICIT=1
LISTEN_ADDR="${SOUT_LISTEN_ADDR:-}"
GATEWAY_PORT="${SOUT_GATEWAY_PORT:-8081}"
DYNAMIC_LOOPBACK="${SOUT_DYNAMIC_LOOPBACK:-}"
QUICK_TUNNEL="${SOUT_QUICK_TUNNEL:-0}"
TUNNEL_DOMAIN="${SOUT_TUNNEL_DOMAIN:-}"
TUNNEL_TOKEN="${SOUT_TUNNEL_TOKEN:-}"
MEM_LIMIT_MB="${SOUT_MEM_LIMIT_MB:-}"
LOCAL_BIN="${SOUT_LOCAL_BIN:-}"
LOCAL_TAR="${SOUT_LOCAL_TAR:-}"
TARGET_VERSION="${SOUT_VERSION:-latest}"
DOWNLOAD_URL="${SOUT_DOWNLOAD_URL:-}"
NONINTERACTIVE="${SOUT_NONINTERACTIVE:-0}"
SKIP_START=0

usage() {
  cat <<'EOF'
用法: sh install-freebsd.sh [选项]

面向 FreeBSD/amd64 非 root 环境的 sout 一键部署脚本。
所有程序、配置与日志均安装在 $HOME/sout（或 --dir 指定目录）下，无需 root 权限。

选项:
  --dir <path>             数据与安装目录（默认: $HOME/sout，也支持环境变量 SOUT_DIR）
  --web-port <port>        Web 面板监听端口（填 0 表示动态回环 127.0.0.1:0；固定端口默认 43322）
  --listen <addr>          Web 监听地址（web-port=0 时默认 127.0.0.1；固定端口时默认 0.0.0.0）
  --gateway-port <port>    内置网关回源端口（默认: 8081；受限环境可填预留 TCP 端口或 0）
  --dynamic-loopback       启用动态回环端口配置（127.0.0.1:0，内部端口紧张机器如 serv00 推荐）
  --quick-tunnel           启用内嵌 Cloudflare 免费临时隧道（免域名/免 Token）
  --tunnel-domain <dom>    可选：Cloudflare 固定隧道域名（如 panel.example.com）
  --tunnel-token <token>   可选：Cloudflare 固定隧道 Token
  --mem-limit <MB>         可选：低内存保护上限（MB，例如 256；留空则使用 FreeBSD 默认 256MB）
  --bin <path>             使用本地已编译的 sout-server 二进制进行安装
  --tar <path>             使用本地 sout-freebsd-amd64.tar.gz 压缩包进行安装
  --repo <owner/repo>      GitHub 仓库（默认: ustdbus/sout）
  --version <tag>          指定 Release 标签（默认: latest）
  --no-start               仅完成安装，暂不自动启动服务
  -y, --yes                非交互模式（使用当前参数或默认值自动安装）
  -h, --help               显示此帮助信息
EOF
}

parse_args() {
  while [ $# -gt 0 ]; do
    case "$1" in
      --dir)
        [ $# -ge 2 ] || { printf '错误: --dir 需要参数\n' >&2; exit 1; }
        WORK_DIR="$2"; shift 2 ;;
      --web-port)
        [ $# -ge 2 ] || { printf '错误: --web-port 需要参数\n' >&2; exit 1; }
        WEB_PORT="$2"; WEB_PORT_EXPLICIT=1; shift 2 ;;
      --listen)
        [ $# -ge 2 ] || { printf '错误: --listen 需要参数\n' >&2; exit 1; }
        LISTEN_ADDR="$2"; shift 2 ;;
      --gateway-port)
        [ $# -ge 2 ] || { printf '错误: --gateway-port 需要参数\n' >&2; exit 1; }
        GATEWAY_PORT="$2"; shift 2 ;;
      --dynamic-loopback)
        DYNAMIC_LOOPBACK="1"; shift ;;
      --quick-tunnel)
        QUICK_TUNNEL=1; shift ;;
      --tunnel-domain)
        [ $# -ge 2 ] || { printf '错误: --tunnel-domain 需要参数\n' >&2; exit 1; }
        TUNNEL_DOMAIN="$2"; shift 2 ;;
      --tunnel-token)
        [ $# -ge 2 ] || { printf '错误: --tunnel-token 需要参数\n' >&2; exit 1; }
        TUNNEL_TOKEN="$2"; shift 2 ;;
      --mem-limit)
        [ $# -ge 2 ] || { printf '错误: --mem-limit 需要参数\n' >&2; exit 1; }
        MEM_LIMIT_MB="$2"; shift 2 ;;
      --bin)
        [ $# -ge 2 ] || { printf '错误: --bin 需要参数\n' >&2; exit 1; }
        LOCAL_BIN="$2"; shift 2 ;;
      --tar)
        [ $# -ge 2 ] || { printf '错误: --tar 需要参数\n' >&2; exit 1; }
        LOCAL_TAR="$2"; shift 2 ;;
      --repo)
        [ $# -ge 2 ] || { printf '错误: --repo 需要参数\n' >&2; exit 1; }
        REPO="$2"; shift 2 ;;
      --version)
        [ $# -ge 2 ] || { printf '错误: --version 需要参数\n' >&2; exit 1; }
        TARGET_VERSION="$2"; shift 2 ;;
      --no-start)
        SKIP_START=1; shift ;;
      -y|--yes)
        NONINTERACTIVE=1; shift ;;
      -h|--help)
        usage; exit 0 ;;
      *)
        printf '错误: 未知参数 %s（使用 --help 查看帮助）\n' "$1" >&2
        exit 1 ;;
    esac
  done
}

is_uint() {
  case "${1:-}" in
    ''|*[!0-9]*) return 1 ;;
    *) return 0 ;;
  esac
}

validate_port_allow_zero() {
  is_uint "$1" || return 1
  [ "$1" -ge 0 ] && [ "$1" -le 65535 ]
}

prompt_read() {
  _pr_var="$1"
  _pr_msg="$2"
  _pr_def="${3:-}"
  _pr_val=""

  if [ "$NONINTERACTIVE" = "1" ]; then
    eval "$_pr_var=\"\$_pr_def\""
    return 0
  fi

  printf '%s' "$_pr_msg"
  if [ -t 0 ]; then
    IFS= read -r _pr_val || _pr_val=""
  elif [ -r /dev/tty ]; then
    IFS= read -r _pr_val < /dev/tty || _pr_val=""
  else
    _pr_val=""
  fi
  _pr_val=$(printf '%s' "$_pr_val" | tr -d '\r\n')
  if [ -z "$_pr_val" ]; then
    _pr_val="$_pr_def"
  fi
  eval "$_pr_var=\"\$_pr_val\""
}

download_file() {
  _url="$1"
  _out="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fSL --connect-timeout 15 --max-time 180 "$_url" -o "$_out"
  elif command -v fetch >/dev/null 2>&1; then
    fetch -T 15 -o "$_out" "$_url"
  elif command -v wget >/dev/null 2>&1; then
    wget -T 15 -O "$_out" "$_url"
  else
    printf '错误: 未找到 curl、fetch 或 wget，无法下载文件。\n' >&2
    return 1
  fi
}

check_environment() {
  OS_NAME=$(uname -s 2>/dev/null || echo "unknown")
  ARCH_NAME=$(uname -m 2>/dev/null || echo "unknown")

  printf '\n'
  printf '================================================================\n'
  printf '  sout FreeBSD/amd64 非 root 轻量部署工具\n'
  printf '================================================================\n'
  printf '  系统环境: %s / %s\n' "$OS_NAME" "$ARCH_NAME"
  printf '  安装目录: %s\n' "$WORK_DIR"

  if [ "$OS_NAME" != "FreeBSD" ]; then
    if [ "${SOUT_ALLOW_NON_FREEBSD:-0}" != "1" ]; then
      printf '\n[!] 当前系统为 %s，并非 FreeBSD。\n' "$OS_NAME" >&2
      printf '    - Linux root 服务器请使用 install.sh\n' >&2
      printf '    - 如需在非 FreeBSD 环境下测试非 root 模式，请设置 SOUT_ALLOW_NON_FREEBSD=1\n' >&2
      exit 1
    else
      printf '  [!] 非 FreeBSD 测试模式已放行 (SOUT_ALLOW_NON_FREEBSD=1)\n'
    fi
  fi

  case "$ARCH_NAME" in
    amd64|x86_64)
      GOARCH="amd64"
      ;;
    *)
      printf '错误: 当前架构 %s 暂未提供 FreeBSD 预编译包（仅支持 amd64/x86_64）。\n' "$ARCH_NAME" >&2
      if [ -z "$LOCAL_BIN" ] && [ -z "$LOCAL_TAR" ]; then
        exit 1
      fi
      GOARCH="$ARCH_NAME"
      ;;
  esac
}

ask_options() {
  if [ -n "$WEB_PORT" ] && ! validate_port_allow_zero "$WEB_PORT"; then
    printf '错误: 无效的 Web 端口: %s（应为 0-65535）\n' "$WEB_PORT" >&2
    exit 1
  fi
  if ! validate_port_allow_zero "$GATEWAY_PORT"; then
    printf '错误: 无效的网关端口: %s（应为 0-65535）\n' "$GATEWAY_PORT" >&2
    exit 1
  fi

  # [第一步] 与 Linux install.sh 保持一致：询问 Cloudflare 隧道与轻量流量分流
  if [ "$NONINTERACTIVE" != "1" ] && [ -z "$TUNNEL_DOMAIN" ] && [ -z "$TUNNEL_TOKEN" ] && [ "$QUICK_TUNNEL" != "1" ]; then
    printf '\n'
    printf '================================================================\n'
    printf '  💡 提示：NAT 机或受限环境推荐开启 Cloudflare 隧道代理，正常主机可不启用。\n'
    printf '  👉 提示：域名与 Token 直接回车将自动开启 Cloudflare 官方免费临时隧道。\n'
    printf '  📌 提示：如使用固定隧道，请提前准备好：\n'
    printf '       1) 已在 Cloudflare 托管的访问域名\n'
    printf '       2) Cloudflare 隧道 Token\n'
    printf '       3) 本地回源端口 [默认 8081；如 serv00 等请填已预留 TCP 端口]\n'
    printf '================================================================\n'
    _want_tun=""
    prompt_read _want_tun "  是否配置 Cloudflare隧道连接与轻量流量分流？[y/N]: " "n"
    case "$_want_tun" in
      y|Y|yes|YES|Yes)
        printf '\n  [Cloudflare 隧道参数设置]\n'
        prompt_read TUNNEL_DOMAIN "  1. 请输入您的访问域名 (如 example.com，直接回车则启用免费临时隧道): " ""
        prompt_read TUNNEL_TOKEN "  2. 请输入 Cloudflare 隧道 Token (直接回车则启用免费临时隧道): " ""
        prompt_read GATEWAY_PORT "  3. 请输入本地回源端口 [默认 ${GATEWAY_PORT}]: " "$GATEWAY_PORT"
        if ! validate_port_allow_zero "$GATEWAY_PORT"; then
          printf '错误: 无效的网关端口: %s\n' "$GATEWAY_PORT" >&2
          exit 1
        fi
        if [ -z "$TUNNEL_DOMAIN" ] || [ -z "$TUNNEL_TOKEN" ]; then
          TUNNEL_DOMAIN=""
          TUNNEL_TOKEN=""
          QUICK_TUNNEL=1
          printf '  [✓] 已选择开启 Cloudflare 官方免费临时隧道 (免域名/免Token)！\n'
        else
          printf '  [✓] 隧道参数已保存！\n'
        fi
        ;;
      *)
        ;;
    esac
  fi

  # [第二步] 后端自动检测与动态回环端口配置（与 Linux 内嵌 sing-box 引导完全统一）
  printf '\n'
  printf '  [✓] 检测到 FreeBSD 非 root 环境，已自动选择 [2] 仅使用 sout 内嵌 sing-box（推荐）\n'

  if [ -z "$DYNAMIC_LOOPBACK" ]; then
    if [ "$WEB_PORT_EXPLICIT" = "1" ] && [ "$WEB_PORT" = "0" ]; then
      DYNAMIC_LOOPBACK="1"
    elif [ "$NONINTERACTIVE" = "1" ]; then
      DYNAMIC_LOOPBACK="0"
    else
      printf '\n'
      printf '================================================================\n'
      printf '  [动态回环端口配置]\n'
      printf '  💡 提示：内部端口紧张的机器，如: serv00 建议开启。\n'
      printf '  开启后，内嵌 sing-box 的隧道回源节点 (vless-argo) 与反代后的 Web 面板\n'
      printf '  将由内核自动分配本机回环临时端口 (127.0.0.1:0)，不占用固定端口额度。\n'
      printf '================================================================\n'
      _dl_choice=""
      prompt_read _dl_choice "  是否启用动态回环端口配置？[y/N] (回车默认 N，输入 Y 则启用): " "n"
      case "$_dl_choice" in
        y|Y|yes|YES|Yes)
          DYNAMIC_LOOPBACK="1"
          printf '  [✓] 已启用动态回环端口配置 (127.0.0.1:0)\n'
          ;;
        *)
          DYNAMIC_LOOPBACK="0"
          printf '  [✓] 保持默认固定本地端口模式\n'
          ;;
      esac
    fi
  fi

  case "$DYNAMIC_LOOPBACK" in
    1|y|Y|yes|YES|true|TRUE) DYNAMIC_LOOPBACK="1" ;;
    *) DYNAMIC_LOOPBACK="0" ;;
  esac

  _has_tunnel=0
  if [ "$QUICK_TUNNEL" = "1" ] || { [ -n "$TUNNEL_DOMAIN" ] && [ -n "$TUNNEL_TOKEN" ]; }; then
    _has_tunnel=1
  fi

  if [ "$WEB_PORT_EXPLICIT" != "1" ]; then
    if [ "$DYNAMIC_LOOPBACK" = "1" ] && [ "$_has_tunnel" = "1" ]; then
      WEB_PORT="0"
    else
      WEB_PORT="43322"
      if [ "$NONINTERACTIVE" != "1" ]; then
        prompt_read WEB_PORT "  请输入 Web 面板监听端口 [默认: ${WEB_PORT}，填 0 可动态分配]: " "$WEB_PORT"
        if ! validate_port_allow_zero "$WEB_PORT"; then
          printf '错误: 无效的 Web 端口: %s\n' "$WEB_PORT" >&2
          exit 1
        fi
      fi
    fi
  fi

  if [ -z "$LISTEN_ADDR" ]; then
    if [ "$WEB_PORT" = "0" ]; then
      LISTEN_ADDR="127.0.0.1"
    else
      LISTEN_ADDR="0.0.0.0"
    fi
  fi
}

install_binary() {
  mkdir -p "$WORK_DIR"
  chmod 700 "$WORK_DIR" 2>/dev/null || true
  BIN_TARGET="${WORK_DIR}/sout-server"

  # 如果已有正在运行的旧实例，先尝试优雅停止，避免覆盖正在执行的文件报 Text file busy
  if [ -x "${WORK_DIR}/sout.sh" ]; then
    "${WORK_DIR}/sout.sh" stop >/dev/null 2>&1 || true
  elif [ -f "${WORK_DIR}/sout.pid" ]; then
    _old_pid=$(cat "${WORK_DIR}/sout.pid" 2>/dev/null | tr -d ' \r\n')
    if is_uint "$_old_pid" && kill -0 "$_old_pid" 2>/dev/null; then
      kill -TERM "$_old_pid" 2>/dev/null || true
      sleep 1
    fi
  fi

  if [ -n "$LOCAL_BIN" ]; then
    if [ ! -f "$LOCAL_BIN" ]; then
      printf '错误: 指定的本地二进制不存在: %s\n' "$LOCAL_BIN" >&2
      exit 1
    fi
    printf '  [+] 使用本地二进制安装: %s\n' "$LOCAL_BIN"
    cp "$LOCAL_BIN" "${BIN_TARGET}.new"
    chmod 755 "${BIN_TARGET}.new"
    mv -f "${BIN_TARGET}.new" "$BIN_TARGET"
  else
    TMP_DIR=$(mktemp -d "${WORK_DIR}/.tmp.XXXXXX")
    trap 'rm -rf "$TMP_DIR"' EXIT INT TERM

    _tar_file=""
    if [ -n "$LOCAL_TAR" ]; then
      if [ ! -f "$LOCAL_TAR" ]; then
        printf '错误: 指定的本地压缩包不存在: %s\n' "$LOCAL_TAR" >&2
        exit 1
      fi
      printf '  [+] 使用本地压缩包安装: %s\n' "$LOCAL_TAR"
      _tar_file="$LOCAL_TAR"
    else
      _asset="sout-freebsd-${GOARCH}.tar.gz"
      if [ -n "$DOWNLOAD_URL" ]; then
        _url="$DOWNLOAD_URL"
      elif [ "$TARGET_VERSION" = "latest" ] || [ -z "$TARGET_VERSION" ]; then
        _url="https://github.com/${REPO}/releases/latest/download/${_asset}"
      else
        _url="https://github.com/${REPO}/releases/download/${TARGET_VERSION}/${_asset}"
      fi
      _tar_file="${TMP_DIR}/${_asset}"
      printf '  [+] 正在下载 %s ...\n' "$_url"
      _dl_ok=0
      if download_file "$_url" "$_tar_file"; then
        _dl_ok=1
      elif [ -z "$DOWNLOAD_URL" ]; then
        _mirror_url="https://ghproxy.net/${_url}"
        printf '  [!] 直连下载失败，尝试镜像源: %s ...\n' "$_mirror_url"
        if download_file "$_mirror_url" "$_tar_file"; then
          _dl_ok=1
        fi
      fi
      if [ "$_dl_ok" != "1" ]; then
        printf '错误: 下载 %s 失败，请检查网络连接（或确认目标 Release 已包含 FreeBSD 包），也可使用 --bin / --tar 进行本地安装。\n' "$_asset" >&2
        exit 1
      fi
    fi

    if ! tar -tzf "$_tar_file" >/dev/null 2>&1; then
      printf '错误: 压缩包校验失败（文件损坏或非有效 tar.gz）: %s\n' "$_tar_file" >&2
      exit 1
    fi

    tar -xzf "$_tar_file" -C "$TMP_DIR"
    if [ -f "${TMP_DIR}/sout-server" ]; then
      cp "${TMP_DIR}/sout-server" "${BIN_TARGET}.new"
    else
      _found_bin=$(find "$TMP_DIR" -type f -name 'sout-server' 2>/dev/null | head -n 1 || true)
      if [ -z "$_found_bin" ]; then
        printf '错误: 压缩包内未找到 sout-server 可执行文件。\n' >&2
        exit 1
      fi
      cp "$_found_bin" "${BIN_TARGET}.new"
    fi
    chmod 755 "${BIN_TARGET}.new"
    mv -f "${BIN_TARGET}.new" "$BIN_TARGET"

    rm -rf "$TMP_DIR"
    trap - EXIT INT TERM
  fi

  _ver_out=""
  if _ver_out=$("$BIN_TARGET" -version 2>&1); then
    printf '  [✓] 二进制安装成功: %s\n' "$_ver_out"
  else
    printf '  [!] 二进制已就位，但试运行失败: %s\n' "$_ver_out"
    printf '      请确认当前环境允许执行用户目录二进制后，运行 %s/sout.sh start 启动。\n' "$WORK_DIR"
  fi
}

seed_configs() {
  # 默认使用内嵌 sing-box 单核模式，最省内存和进程数
  printf 'sing-box' > "${WORK_DIR}/panel_mode"
  printf '%s' "${DYNAMIC_LOOPBACK:-0}" > "${WORK_DIR}/dynamic_loopback"

  # 探测公网 IPv4/IPv6 网络栈并落盘 network_mode（与 Linux install.sh 保持一致）
  if command -v curl >/dev/null 2>&1; then
    _v4=$(curl -s4m 3 https://api.ipify.org 2>/dev/null || curl -s4m 3 https://checkip.amazonaws.com 2>/dev/null || true)
    _v6=$(curl -s6m 3 https://api64.ipify.org 2>/dev/null || curl -s6m 3 https://ipv6.icanhazip.com 2>/dev/null || true)
    _v4=$(printf '%s' "$_v4" | tr -d ' \r\n')
    _v6=$(printf '%s' "$_v6" | tr -d ' \r\n')
    case "$_v6" in *:*) ;; *) _v6="" ;; esac
    if [ -n "$_v4" ] && [ -n "$_v6" ]; then
      printf 'dual_stack\n' > "${WORK_DIR}/network_mode"
      printf '%s\n' "$_v4" > "${WORK_DIR}/host_ip"
      printf '%s\n' "$_v4" > "${WORK_DIR}/host_ipv4"
      printf '%s\n' "$_v6" > "${WORK_DIR}/host_ipv6"
    elif [ -z "$_v4" ] && [ -n "$_v6" ]; then
      printf 'ipv6_only\n' > "${WORK_DIR}/network_mode"
      printf '%s\n' "$_v6" > "${WORK_DIR}/host_ip"
      printf '%s\n' "$_v6" > "${WORK_DIR}/host_ipv6"
    elif [ -n "$_v4" ]; then
      printf 'ipv4_only\n' > "${WORK_DIR}/network_mode"
      printf '%s\n' "$_v4" > "${WORK_DIR}/host_ip"
      printf '%s\n' "$_v4" > "${WORK_DIR}/host_ipv4"
    fi
  fi

  # 写入运行环境配置（sout.sh 启动时读取）
  cat > "${WORK_DIR}/sout.env" <<EOF
WORK_DIR="${WORK_DIR}"
WEB_PORT="${WEB_PORT}"
GATEWAY_PORT="${GATEWAY_PORT}"
SOUT_RESTRICTED_PORTS="${DYNAMIC_LOOPBACK:-0}"
SOUT_QUICK_TUNNEL="${QUICK_TUNNEL}"
SOUT_MEM_LIMIT_MB="${MEM_LIMIT_MB}"
REPO="${REPO}"
EOF
  chmod 600 "${WORK_DIR}/sout.env"

  # 初始化 settings.json（仅在首次安装且文件不存在时创建）
  if [ ! -f "${WORK_DIR}/settings.json" ]; then
    cat > "${WORK_DIR}/settings.json" <<EOF
{
  "port": ${WEB_PORT},
  "listen_addr": "${LISTEN_ADDR}"
}
EOF
    chmod 600 "${WORK_DIR}/settings.json"
  fi

  # 若提供了 Cloudflare 固定隧道参数或开启快速临时隧道，写入 gateway_meta.json
  _bp=""
  if [ -f "${WORK_DIR}/basepath" ]; then
    _bp=$(tr -d ' /\r\n' < "${WORK_DIR}/basepath" 2>/dev/null || true)
  fi
  _gw_node_port=2082
  [ "${DYNAMIC_LOOPBACK:-0}" = "1" ] && _gw_node_port=0
  if [ -n "$TUNNEL_DOMAIN" ] && [ -n "$TUNNEL_TOKEN" ]; then
    cat > "${WORK_DIR}/gateway_meta.json" <<EOF
{
  "enabled": true,
  "mode": "named_tunnel",
  "domain": "${TUNNEL_DOMAIN}",
  "tunnel_token": "${TUNNEL_TOKEN}",
  "tunnel_port": ${GATEWAY_PORT},
  "tunnel_engine": "sing-box",
  "sout_port": ${WEB_PORT},
  "sout_path": "${_bp}",
  "node_port": ${_gw_node_port},
  "ws_path": "wsargo",
  "protocol": "quic"
}
EOF
    chmod 600 "${WORK_DIR}/gateway_meta.json"
    printf '  [✓] 已写入 Cloudflare 固定隧道配置: %s (网关回源端口: %s)\n' "$TUNNEL_DOMAIN" "$GATEWAY_PORT"
  elif [ "$QUICK_TUNNEL" = "1" ] && [ ! -f "${WORK_DIR}/gateway_meta.json" ]; then
    cat > "${WORK_DIR}/gateway_meta.json" <<EOF
{
  "enabled": true,
  "mode": "quick_tunnel",
  "domain": "",
  "tunnel_token": "",
  "tunnel_port": ${GATEWAY_PORT},
  "tunnel_engine": "sing-box",
  "sout_port": ${WEB_PORT},
  "sout_path": "${_bp}",
  "node_port": ${_gw_node_port},
  "ws_path": "wsargo",
  "protocol": "quic"
}
EOF
    chmod 600 "${WORK_DIR}/gateway_meta.json"
    printf '  [✓] 已启用 Cloudflare 免费临时隧道 (网关回源端口: %s)\n' "$GATEWAY_PORT"
  fi
}

generate_manage_script() {
  _ctl="${WORK_DIR}/sout.sh"
  cat > "$_ctl" <<EOF
#!/bin/sh
# sout FreeBSD/amd64 非 root 运维管理脚本
set -e

DEFAULT_WORK_DIR="${WORK_DIR}"
EOF
  cat >> "$_ctl" <<'CTL_EOF'
WORK_DIR="${SOUT_DIR:-$DEFAULT_WORK_DIR}"
ENV_FILE="${WORK_DIR}/sout.env"
[ -f "$ENV_FILE" ] && . "$ENV_FILE"

BIN="${WORK_DIR}/sout-server"
PID_FILE="${WORK_DIR}/sout.pid"
LOG_FILE="${WORK_DIR}/sout.log"
REPO="${REPO:-ustdbus/sout}"
WEB_PORT="${WEB_PORT:-0}"
GATEWAY_PORT="${GATEWAY_PORT:-0}"

is_uint() {
  case "${1:-}" in
    ''|*[!0-9]*) return 1 ;;
    *) return 0 ;;
  esac
}

json_get() {
  _f="${1:-}"
  _k="${2:-}"
  _def="${3:-}"
  [ -f "$_f" ] || { printf '%s\n' "$_def"; return 0; }
  if [ -x "$BIN" ]; then
    _out=$("$BIN" tool json-get "$_f" "$_k" "$_def" 2>/dev/null || true)
    if [ -n "$_out" ]; then
      printf '%s\n' "$_out"
      return 0
    fi
  fi
  _val=$(grep -oE "\"${_k}\"[[:space:]]*:[[:space:]]*(\"[^\"]*\"|[0-9.]+|true|false|null)" "$_f" 2>/dev/null | head -n 1 | awk -F: '{print $2}' | tr -d ' "\r\n' || true)
  if [ -n "$_val" ] && [ "$_val" != "null" ]; then
    printf '%s\n' "$_val"
  else
    printf '%s\n' "$_def"
  fi
}

get_pid() {
  [ -f "$PID_FILE" ] || return 1
  _p=$(cat "$PID_FILE" 2>/dev/null | tr -d ' \r\n')
  is_uint "$_p" || return 1
  printf '%s\n' "$_p"
}

is_running() {
  _p=$(get_pid) || return 1
  kill -0 "$_p" 2>/dev/null || return 1
  _cmd=$(ps -p "$_p" -o command= 2>/dev/null || ps -p "$_p" -o args= 2>/dev/null || true)
  case "$_cmd" in
    *sout-server*) return 0 ;;
    *) return 1 ;;
  esac
}

read_web_port() {
  if [ -s "${WORK_DIR}/web.port" ]; then
    _wp=$(tr -d ' \r\n' < "${WORK_DIR}/web.port" 2>/dev/null || true)
    if is_uint "$_wp" && [ "$_wp" -gt 0 ]; then
      printf '%s\n' "$_wp"
      return 0
    fi
  fi
  if [ -f "${WORK_DIR}/settings.json" ]; then
    _sp=$(json_get "${WORK_DIR}/settings.json" port "")
    if is_uint "$_sp" && [ "$_sp" -gt 0 ]; then
      printf '%s\n' "$_sp"
      return 0
    fi
  fi
  printf '%s\n' "${WEB_PORT:-0}"
}

read_gateway_port() {
  if [ -s "${WORK_DIR}/gateway.port" ]; then
    _gp=$(tr -d ' \r\n' < "${WORK_DIR}/gateway.port" 2>/dev/null || true)
    if is_uint "$_gp" && [ "$_gp" -gt 0 ]; then
      printf '%s\n' "$_gp"
      return 0
    fi
  fi
  if [ -f "${WORK_DIR}/gateway_meta.json" ]; then
    _mp=$(json_get "${WORK_DIR}/gateway_meta.json" tunnel_port "")
    if is_uint "$_mp" && [ "$_mp" -gt 0 ]; then
      printf '%s\n' "$_mp"
      return 0
    fi
  fi
  printf '0\n'
}

read_basepath() {
  if [ -s "${WORK_DIR}/basepath" ]; then
    _bp=$(tr -d ' \r\n' < "${WORK_DIR}/basepath" 2>/dev/null || true)
    _bp="/${_bp#/}"
    _bp="${_bp%/}/"
    printf '%s\n' "$_bp"
    return 0
  fi
  printf '/\n'
}

read_password() {
  if [ -s "${WORK_DIR}/password" ]; then
    tr -d ' \r\n' < "${WORK_DIR}/password" 2>/dev/null || true
    printf '\n'
  else
    printf '(尚未生成)\n'
  fi
}

save_env() {
  cat > "$ENV_FILE" <<EOF
WORK_DIR="${WORK_DIR}"
WEB_PORT="${WEB_PORT}"
GATEWAY_PORT="${GATEWAY_PORT}"
SOUT_RESTRICTED_PORTS="${SOUT_RESTRICTED_PORTS:-0}"
SOUT_QUICK_TUNNEL="${SOUT_QUICK_TUNNEL:-0}"
SOUT_MEM_LIMIT_MB="${SOUT_MEM_LIMIT_MB:-}"
REPO="${REPO}"
EOF
  chmod 600 "$ENV_FILE"
}

cmd_start() {
  if [ ! -x "$BIN" ]; then
    printf '错误: 未找到可执行文件 %s\n' "$BIN" >&2
    return 1
  fi
  if is_running; then
    printf '[i] sout-server 已在运行中 (PID: %s)\n' "$(get_pid)"
    return 0
  fi

  mkdir -p "$WORK_DIR"
  rm -f "${WORK_DIR}/web.port" "${WORK_DIR}/gateway.port" "${WORK_DIR}/quick_tunnel.domain" 2>/dev/null || true

  _start_port="${WEB_PORT:-0}"
  if [ -f "${WORK_DIR}/settings.json" ]; then
    _cfg_port=$(json_get "${WORK_DIR}/settings.json" port "")
    if is_uint "$_cfg_port"; then
      _start_port="$_cfg_port"
    fi
  fi

  printf '[%s] [sout.sh] 启动 sout-server (dir=%s, web=%s)\n' \
    "$(date '+%Y-%m-%d %H:%M:%S')" "$WORK_DIR" "$_start_port" >> "$LOG_FILE"

  # 后台启动：使用 nohup + 重定向标准流，PID 精确写入 sout.pid
  set -- -dir "$WORK_DIR" -non-root -web "$_start_port"
  if [ "${SOUT_QUICK_TUNNEL:-0}" = "1" ] && [ ! -f "${WORK_DIR}/gateway_meta.json" ]; then
    set -- "$@" -quick-tunnel
  fi

  if [ -n "${SOUT_MEM_LIMIT_MB:-}" ]; then
    nohup env SOUT_DIR="$WORK_DIR" SOUT_NON_ROOT=1 SOUT_RESTRICTED_PORTS="${SOUT_RESTRICTED_PORTS:-0}" SOUT_MEM_LIMIT_MB="$SOUT_MEM_LIMIT_MB" \
      "$BIN" "$@" >> "$LOG_FILE" 2>&1 < /dev/null &
  else
    nohup env SOUT_DIR="$WORK_DIR" SOUT_NON_ROOT=1 SOUT_RESTRICTED_PORTS="${SOUT_RESTRICTED_PORTS:-0}" \
      "$BIN" "$@" >> "$LOG_FILE" 2>&1 < /dev/null &
  fi
  _new_pid=$!
  printf '%s\n' "$_new_pid" > "$PID_FILE"

  # 等待进程稳定并等待 web.port / password / basepath 就绪（最多 10 秒）
  _i=0
  while [ "$_i" -lt 10 ]; do
    sleep 1
    if ! is_running; then
      printf '[!] sout-server 启动后异常退出，最近日志:\n' >&2
      tail -n 25 "$LOG_FILE" 2>/dev/null || true
      rm -f "$PID_FILE" 2>/dev/null || true
      return 1
    fi
    if [ -s "${WORK_DIR}/web.port" ] && [ -s "${WORK_DIR}/password" ] && [ -s "${WORK_DIR}/basepath" ]; then
      break
    fi
    _i=$((_i + 1))
  done

  printf '[✓] sout-server 启动成功 (PID: %s)\n' "$_new_pid"
  cmd_info
}

cmd_stop() {
  if ! is_running; then
    rm -f "$PID_FILE" "${WORK_DIR}/web.port" "${WORK_DIR}/gateway.port" "${WORK_DIR}/quick_tunnel.domain" 2>/dev/null || true
    printf '[i] sout-server 当前未运行。\n'
    return 0
  fi

  _p=$(get_pid)
  printf '[+] 正在停止 sout-server (PID: %s)...\n' "$_p"
  kill -TERM "$_p" 2>/dev/null || true

  _i=0
  while [ "$_i" -lt 8 ]; do
    if ! is_running; then
      break
    fi
    sleep 1
    _i=$((_i + 1))
  done

  if is_running; then
    printf '[!] 优雅退出超时，发送 SIGKILL...\n'
    kill -KILL "$_p" 2>/dev/null || true
    sleep 1
  fi

  rm -f "$PID_FILE" "${WORK_DIR}/web.port" "${WORK_DIR}/gateway.port" "${WORK_DIR}/quick_tunnel.domain" 2>/dev/null || true
  printf '[✓] sout-server 已停止。\n'
}

cmd_restart() {
  cmd_stop
  cmd_start
}

cmd_info() {
  _wp=$(read_web_port)
  _gp=$(read_gateway_port)
  _bp=$(read_basepath)
  _pw=$(read_password)
  _listen=$(json_get "${WORK_DIR}/settings.json" listen_addr "127.0.0.1")
  [ -z "$_listen" ] && _listen="0.0.0.0"

  _gw_en="false"
  _gw_mode=""
  _gw_dom=""
  _gw_sp=""
  if [ -f "${WORK_DIR}/gateway_meta.json" ]; then
    _gw_en=$(json_get "${WORK_DIR}/gateway_meta.json" enabled "false")
    _gw_mode=$(json_get "${WORK_DIR}/gateway_meta.json" mode "")
    _gw_dom=$(json_get "${WORK_DIR}/gateway_meta.json" domain "")
    _gw_sp=$(json_get "${WORK_DIR}/gateway_meta.json" sout_path "")
  fi
  if [ -z "$_gw_dom" ] && [ -s "${WORK_DIR}/quick_tunnel.domain" ]; then
    _gw_dom=$(tr -d ' \r\n' < "${WORK_DIR}/quick_tunnel.domain" 2>/dev/null || true)
  fi

  printf '\n'
  printf '%s\n' '----------------------------------------------------------------'
  printf '  sout 运行与访问信息 (非 root 模式)\n'
  printf '%s\n' '----------------------------------------------------------------'
  printf '  工作目录:    %s\n' "$WORK_DIR"
  printf '  Web 监听:    %s:%s\n' "$_listen" "$_wp"
  if [ "$_gp" -gt 0 ] 2>/dev/null; then
    printf '  网关回源:    127.0.0.1:%s\n' "$_gp"
  fi
  printf '  访问路径:    %s\n' "$_bp"
  printf '  访问口令:    %s\n' "$_pw"
  if [ "$_wp" -gt 0 ] 2>/dev/null; then
    printf '  本地地址:    http://127.0.0.1:%s%s\n' "$_wp" "$_bp"
  fi
  if [ "$_gw_en" = "true" ] && [ -n "$_gw_dom" ]; then
    _path_clean="${_gw_sp:-${_bp#/}}"
    _path_clean="${_path_clean%/}"
    printf '  隧道面板:    https://%s/%s/\n' "$_gw_dom" "$_path_clean"
    printf '  隧道订阅:    https://%s/%s/sub=%s\n' "$_gw_dom" "$_path_clean" "$_pw"
  elif [ "$_gw_en" = "true" ]; then
    case "$_gw_mode" in
      quick|quick_tunnel|temporary|temp|trycloudflare)
        printf '  临时隧道:    正在分配 trycloudflare.com 域名，请数秒后执行 sout.sh info 查看\n'
        ;;
    esac
  fi
  printf '  日志文件:    %s\n' "$LOG_FILE"
  printf '%s\n' '----------------------------------------------------------------'
}

cmd_status() {
  _ver="unknown"
  if [ -x "$BIN" ]; then
    _ver=$("$BIN" -version 2>/dev/null | awk '{print $2}' || echo "unknown")
  fi
  printf '================================================================\n'
  printf '  sout 状态概览 (FreeBSD 非 root)\n'
  printf '================================================================\n'
  printf '  程序版本:    %s\n' "$_ver"
  if is_running; then
    _p=$(get_pid)
    # FreeBSD ps 需分开指定 -o rss= 与 -o etime=，避免逗号被当作列标题
    _rss=$(ps -p "$_p" -o rss= 2>/dev/null | tr -d ' \r\n' || true)
    _etime=$(ps -p "$_p" -o etime= 2>/dev/null | tr -d ' \r\n' || true)
    _extra=""
    [ -n "$_rss" ] && _extra="RSS=${_rss}KB"
    if [ -n "$_etime" ]; then
      if [ -n "$_extra" ]; then
        _extra="${_extra}, 运行时长=${_etime}"
      else
        _extra="运行时长=${_etime}"
      fi
    fi
    printf '  运行状态:    运行中 (PID: %s%s)\n' "$_p" "${_extra:+, $_extra}"
  else
    printf '  运行状态:    未运行\n'
  fi

  cmd_info
}

cmd_logs() {
  if [ ! -f "$LOG_FILE" ]; then
    printf '[i] 日志文件尚不存在: %s\n' "$LOG_FILE"
    return 0
  fi
  if [ "${1:-}" = "-f" ]; then
    tail -n 50 -f "$LOG_FILE"
  else
    _n="${1:-50}"
    is_uint "$_n" || _n=50
    tail -n "$_n" "$LOG_FILE"
  fi
}

cmd_port() {
  _new_port="${1:-}"
  if [ -z "$_new_port" ]; then
    printf '请输入新的 Web 端口（0 表示动态分配本地回环端口，或填入自定义可用端口）: '
    IFS= read -r _new_port || return 1
    _new_port=$(printf '%s' "$_new_port" | tr -d ' \r\n')
  fi
  if ! is_uint "$_new_port" || [ "$_new_port" -lt 0 ] || [ "$_new_port" -gt 65535 ]; then
    printf '错误: 端口必须为 0-65535 之间的整数\n' >&2
    return 1
  fi
  _new_listen="0.0.0.0"
  [ "$_new_port" = "0" ] && _new_listen="127.0.0.1"

  WEB_PORT="$_new_port"
  save_env
  if [ -f "${WORK_DIR}/settings.json" ] && [ -x "$BIN" ] && \
     "$BIN" tool json-set "${WORK_DIR}/settings.json" port "$_new_port" --type int >/dev/null 2>&1 && \
     "$BIN" tool json-set "${WORK_DIR}/settings.json" listen_addr "$_new_listen" >/dev/null 2>&1; then
    :
  else
    cat > "${WORK_DIR}/settings.json" <<EOF
{
  "port": ${_new_port},
  "listen_addr": "${_new_listen}"
}
EOF
    chmod 600 "${WORK_DIR}/settings.json"
  fi
  printf '[✓] 已更新 Web 端口为 %s (监听地址: %s)\n' "$_new_port" "$_new_listen"
  if is_running; then
    cmd_restart
  fi
}

cmd_tunnel() {
  _sub="${1:-}"
  case "$_sub" in
    off|disable|clear)
      SOUT_QUICK_TUNNEL=0
      save_env
      rm -f "${WORK_DIR}/gateway_meta.json" "${WORK_DIR}/quick_tunnel.domain"
      if [ -x "$BIN" ] && [ -f "${WORK_DIR}/singbox_config.json" ]; then
        SOUT_DIR="$WORK_DIR" "$BIN" tool singbox-clean-cf "${WORK_DIR}/singbox_config.json" >/dev/null 2>&1 || true
      fi
      printf '[✓] 已清除内置隧道配置。\n'
      is_running && cmd_restart
      return 0
      ;;
    quick)
      _bp=""
      if [ -s "${WORK_DIR}/basepath" ]; then
        _bp=$(tr -d ' /\r\n' < "${WORK_DIR}/basepath" 2>/dev/null || true)
      fi
      if [ -x "$BIN" ] && [ -f "${WORK_DIR}/singbox_config.json" ]; then
        SOUT_DIR="$WORK_DIR" "$BIN" tool singbox-clean-cf "${WORK_DIR}/singbox_config.json" >/dev/null 2>&1 || true
      fi
      SOUT_QUICK_TUNNEL=1
      GATEWAY_PORT="${GATEWAY_PORT:-0}"
      save_env
      cat > "${WORK_DIR}/gateway_meta.json" <<EOF
{
  "enabled": true,
  "mode": "quick_tunnel",
  "domain": "",
  "tunnel_token": "",
  "tunnel_port": ${GATEWAY_PORT},
  "tunnel_engine": "sing-box",
  "sout_port": 0,
  "sout_path": "${_bp}",
  "protocol": "quic"
}
EOF
      chmod 600 "${WORK_DIR}/gateway_meta.json"
      printf '[✓] 已启用 Cloudflare 免费临时隧道 (回源端口: %s)\n' "$GATEWAY_PORT"
      if is_running; then
        cmd_restart
      else
        printf '[i] 请执行 %s/sout.sh start 启动服务。\n' "$WORK_DIR"
      fi
      return 0
      ;;
  esac

  printf '\n[Cloudflare 隧道与轻量网关配置]\n'
  printf '  提示: 网关回源端口填 0 即可自动分配本地回环回源端口。\n'
  printf '  1) 开启免费临时隧道（免域名/免 Token，即开即用）\n'
  printf '  2) 配置固定隧道（输入自定义域名与 Token）\n'
  printf '  3) 关闭隧道配置\n'
  printf '  请选择 [1-3] (直接回车取消): '
  IFS= read -r _tmode || return 0
  _tmode=$(printf '%s' "$_tmode" | tr -d ' \r\n')
  case "$_tmode" in
    1) cmd_tunnel quick; return $? ;;
    3) cmd_tunnel off; return $? ;;
    2) ;;
    *) printf '已取消。\n'; return 0 ;;
  esac

  printf '  1) 隧道访问域名（如 panel.example.com，留空取消）: '
  IFS= read -r _dom || return 0
  _dom=$(printf '%s' "$_dom" | tr -d ' \r\n')
  [ -z "$_dom" ] && { printf '已取消。\n'; return 0; }

  printf '  2) Cloudflare 隧道 Token: '
  IFS= read -r _tok || return 0
  _tok=$(printf '%s' "$_tok" | tr -d ' \r\n')
  [ -z "$_tok" ] && { printf '错误: Token 不能为空。\n' >&2; return 1; }

  printf '  3) 内置网关回源端口 [默认: 0]: '
  IFS= read -r _gp || _gp="0"
  _gp=$(printf '%s' "$_gp" | tr -d ' \r\n')
  [ -z "$_gp" ] && _gp="0"
  if ! is_uint "$_gp" || [ "$_gp" -lt 0 ] || [ "$_gp" -gt 65535 ]; then
    printf '错误: 无效端口: %s\n' "$_gp" >&2
    return 1
  fi

  SOUT_QUICK_TUNNEL=0
  GATEWAY_PORT="$_gp"
  save_env

  _bp=""
  if [ -s "${WORK_DIR}/basepath" ]; then
    _bp=$(tr -d ' /\r\n' < "${WORK_DIR}/basepath" 2>/dev/null || true)
  fi
  _cur_wp=$(read_web_port)

  cat > "${WORK_DIR}/gateway_meta.json" <<EOF
{
  "enabled": true,
  "mode": "named_tunnel",
  "domain": "${_dom}",
  "tunnel_token": "${_tok}",
  "tunnel_port": ${_gp},
  "tunnel_engine": "sing-box",
  "sout_port": ${_cur_wp},
  "sout_path": "${_bp}",
  "protocol": "quic"
}
EOF
  chmod 600 "${WORK_DIR}/gateway_meta.json"
  printf '[✓] 已保存 Cloudflare 隧道配置 (%s, 回源端口: %s)\n' "$_dom" "$_gp"
  if is_running; then
    cmd_restart
  else
    printf '[i] 请执行 %s/sout.sh start 启动服务。\n' "$WORK_DIR"
  fi
}

download_file() {
  _url="$1"
  _out="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fSL --connect-timeout 15 --max-time 180 "$_url" -o "$_out"
  elif command -v fetch >/dev/null 2>&1; then
    fetch -T 15 -o "$_out" "$_url"
  elif command -v wget >/dev/null 2>&1; then
    wget -T 15 -O "$_out" "$_url"
  else
    printf '错误: 未找到 curl / fetch / wget。\n' >&2
    return 1
  fi
}

cmd_update() {
  _up_bin=""
  _up_tar=""
  _up_ver="latest"
  while [ $# -gt 0 ]; do
    case "$1" in
      --bin)
        [ $# -ge 2 ] || { printf '错误: --bin 需要参数\n' >&2; return 1; }
        _up_bin="$2"; shift 2 ;;
      --tar)
        [ $# -ge 2 ] || { printf '错误: --tar 需要参数\n' >&2; return 1; }
        _up_tar="$2"; shift 2 ;;
      --version)
        [ $# -ge 2 ] || { printf '错误: --version 需要参数\n' >&2; return 1; }
        _up_ver="$2"; shift 2 ;;
      *)
        printf '错误: 未知更新参数 %s\n' "$1" >&2
        return 1 ;;
    esac
  done

  _was_running=0
  is_running && _was_running=1

  if [ -n "$_up_bin" ]; then
    [ -f "$_up_bin" ] || { printf '错误: 文件不存在: %s\n' "$_up_bin" >&2; return 1; }
    cmd_stop
    cp "$_up_bin" "${BIN}.new"
    chmod 755 "${BIN}.new"
    mv -f "${BIN}.new" "$BIN"
  else
    _tmp=$(mktemp -d "${WORK_DIR}/.upd.XXXXXX")
    _tar="${_tmp}/sout-freebsd-amd64.tar.gz"
    if [ -n "$_up_tar" ]; then
      [ -f "$_up_tar" ] || { rm -rf "$_tmp"; printf '错误: 文件不存在: %s\n' "$_up_tar" >&2; return 1; }
      _tar="$_up_tar"
    else
      if [ "$_up_ver" = "latest" ]; then
        _url="https://github.com/${REPO}/releases/latest/download/sout-freebsd-amd64.tar.gz"
      else
        _url="https://github.com/${REPO}/releases/download/${_up_ver}/sout-freebsd-amd64.tar.gz"
      fi
      printf '[+] 正在下载更新: %s\n' "$_url"
      if ! download_file "$_url" "$_tar"; then
        rm -rf "$_tmp"
        printf '错误: 下载更新失败。\n' >&2
        return 1
      fi
    fi

    if ! tar -tzf "$_tar" >/dev/null 2>&1; then
      rm -rf "$_tmp"
      printf '错误: 更新包损坏。\n' >&2
      return 1
    fi
    tar -xzf "$_tar" -C "$_tmp"
    [ -f "${_tmp}/sout-server" ] || { rm -rf "$_tmp"; printf '错误: 更新包缺少 sout-server。\n' >&2; return 1; }
    cmd_stop
    cp "${_tmp}/sout-server" "${BIN}.new"
    chmod 755 "${BIN}.new"
    mv -f "${BIN}.new" "$BIN"
    rm -rf "$_tmp"
  fi

  printf '[✓] 更新完成: %s\n' "$("$BIN" -version 2>/dev/null || echo 'ok')"
  if [ "$_was_running" = "1" ]; then
    cmd_start
  fi
}

cmd_uninstall() {
  _force=0
  [ "${1:-}" = "--yes" ] || [ "${1:-}" = "-y" ] && _force=1

  if [ "$_force" != "1" ]; then
    printf '确认彻底卸载 sout 并删除 %s 下的所有文件？[y/N]: ' "$WORK_DIR"
    IFS= read -r _ans || _ans="n"
    case "$_ans" in
      y|Y|yes|YES) ;;
      *) printf '已取消卸载。\n'; return 0 ;;
    esac
  fi

  cmd_stop >/dev/null 2>&1 || true

  # 仅当 $HOME/bin/sout 指向当前工作目录脚本时才移除
  if [ -L "$HOME/bin/sout" ]; then
    _link_target=$(readlink "$HOME/bin/sout" 2>/dev/null || true)
    if [ "$_link_target" = "${WORK_DIR}/sout.sh" ]; then
      rm -f "$HOME/bin/sout" 2>/dev/null || true
    fi
  fi

  cd "$HOME" 2>/dev/null || cd /
  rm -rf "$WORK_DIR"
  printf '[✓] sout 已彻底卸载，相关文件已清理干净。\n'
}

show_menu() {
  while :; do
    printf '\n'
    cmd_status
    printf '  1) 启动服务          2) 停止服务\n'
    printf '  3) 重启服务          4) 查看实时日志\n'
    printf '  5) 查看面板与口令    6) 修改 Web 端口\n'
    printf '  7) 配置 CF 隧道      8) 检查并更新程序\n'
    printf '  9) 一键干净卸载      0) 退出\n'
    printf '%s\n' '----------------------------------------------------------------'
    printf '请输入选项 [0-9]: '
    IFS= read -r _choice || break
    _choice=$(printf '%s' "$_choice" | tr -d ' \r\n')
    case "$_choice" in
      1) cmd_start || true ;;
      2) cmd_stop || true ;;
      3) cmd_restart || true ;;
      4) cmd_logs -f || true ;;
      5) cmd_info || true ;;
      6) cmd_port || true ;;
      7) cmd_tunnel || true ;;
      8) cmd_update || true ;;
      9) cmd_uninstall; break ;;
      0|q|Q) break ;;
      *) printf '无效选项，请重新输入。\n' ;;
    esac
  done
}

case "${1:-}" in
  start)     shift; cmd_start "$@" ;;
  stop)      shift; cmd_stop "$@" ;;
  restart)   shift; cmd_restart "$@" ;;
  status)    shift; cmd_status "$@" ;;
  info)      shift; cmd_info "$@" ;;
  logs|log)  shift; cmd_logs "$@" ;;
  port)      shift; cmd_port "$@" ;;
  tunnel)    shift; cmd_tunnel "$@" ;;
  update)    shift; cmd_update "$@" ;;
  uninstall) shift; cmd_uninstall "$@" ;;
  -h|--help|help)
    cat <<'HELP_EOF'
用法: sout.sh [命令]
  (无参数)             打开交互式运维菜单
  start                后台启动 sout-server
  stop                 停止 sout-server
  restart              重启 sout-server
  status               查看运行状态、PID 与端口
  info                 查看面板口令、路径、端口与隧道/订阅链接
  logs [N|-f]          查看最近 N 行日志或实时跟踪
  port [PORT]          修改 Web 端口（0 为动态端口，或填可用固定端口）
  tunnel [quick|off]   配置免费临时隧道、固定隧道或关闭隧道
  update [--bin|--tar|--version] 更新 sout-server
  uninstall [--yes]    一键干净卸载
HELP_EOF
    ;;
  "")
    show_menu
    ;;
  *)
    printf '未知命令: %s（使用 --help 查看用法）\n' "$1" >&2
    exit 1
    ;;
esac
CTL_EOF
  chmod 755 "$_ctl"
}

setup_shortcut() {
  if mkdir -p "$HOME/bin" 2>/dev/null; then
    ln -sf "${WORK_DIR}/sout.sh" "$HOME/bin/sout" 2>/dev/null || true
  fi
}

main() {
  parse_args "$@"
  check_environment
  ask_options
  install_binary
  seed_configs
  generate_manage_script
  setup_shortcut

  if [ "$SKIP_START" = "0" ]; then
    "${WORK_DIR}/sout.sh" start || true
  fi

  printf '\n'
  printf '================================================================\n'
  printf '  部署完成！常用管理命令:\n'
  printf '    交互菜单:  %s/sout.sh\n' "$WORK_DIR"
  printf '    查看状态:  %s/sout.sh status\n' "$WORK_DIR"
  printf '    查看口令:  %s/sout.sh info\n' "$WORK_DIR"
  printf '    查看日志:  %s/sout.sh logs -f\n' "$WORK_DIR"
  printf '    彻底卸载:  %s/sout.sh uninstall\n' "$WORK_DIR"
  if [ -L "$HOME/bin/sout" ]; then
    printf '    快捷链接:  %s/bin/sout（若已加入 PATH 可直接输入 sout）\n' "$HOME"
  fi
  printf '================================================================\n'
}

main "$@"
