# debian-systemd-rest

> 极简的 Debian systemd 进程管理 REST API。**零第三方依赖**，单文件二进制。

[![Release](https://img.shields.io/github/v/release/hochenggang/debian-systemd-rest)](https://github.com/hochenggang/debian-systemd-rest/releases)
[![Go](https://img.shields.io/badge/go-1.22%2B-00ADD8)](https://go.dev)
[![License](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

## 它做什么

提供一个 HTTP 接口，让你通过 **JSON** 创建 / 更新 / 删除一个被 systemd 守护的进程。

每个"项目" = 一个 nologin 系统用户 + 一个二进制文件 + 一组环境变量 + 一个 systemd service。

## 特性

- 🚀 **零依赖**：仅用 Go 标准库，单文件二进制 ~6MB
- 🔗 **HTTP 拉取二进制**：传一个 `bin_url` 就完事
- 🔐 **用户隔离**：每个项目自动创建同名 **nologin 系统用户 + 组**，目录权限 `0750`
- 🔒 **Token 鉴权**：`X-API-Token` + `crypto/subtle.ConstantTimeCompare`
- 🔁 **部分更新**：PUT 一次可以只换二进制 / 只改 env / 两者都改
- 🌐 **CORS**：开箱即用

## 一键安装

```sh
curl -fsSL https://raw.githubusercontent.com/hochenggang/debian-systemd-rest/main/install.sh | sudo sh
```

安装器会**依次**：
1. 询问 `Install debian-systemd-rest? [Y/n]`（回车 = 安装）
2. 尝试从 GitHub Releases 拉取最新 tag
3. 询问 `拉取 debian-systemd-rest 二进制可执行文件的 URL？`（回车 = GitHub 链接；可粘贴自定义 URL）
4. 下载 → 装到 `/usr/local/bin/debian-systemd-rest`
5. 随机生成 **128-bit token** 写入 `/etc/default/debian-systemd-rest`（**仅在末尾打印一次**，请保存）
6. 写入 `/etc/systemd/system/debian-systemd-rest.service` systemd unit 文件

环境变量（可选）：
- `VERSION=v0.1.0` —— 跳过 GitHub API，手动指定版本
- `LISTEN_ADDR=0.0.0.0:19080` —— 监听地址（默认 `:19080`）
- `YES=1` —— 全程非交互（适合 CI；URL/TOKEN 也可走环境变量）

## 快速开始

```sh
# 1. 启动
sudo systemctl start debian-systemd-rest
sudo systemctl enable debian-systemd-rest

# 2. 创建一个项目（TOKEN 就是 install.sh 末尾打印的 32 位十六进制串）
curl -X POST http://127.0.0.1:8080/api/v1/project \
  -H "X-API-Token: $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "project_name": "myapi",
    "bin_url":      "https://github.com/me/myapi/releases/latest/download/myapi-linux-amd64",
    "env": {
      "PORT":        "18080",
      "DB_URL":      "postgres://localhost/mydb",
      "LOG_LEVEL":   "info"
    }
  }'
```

## 配置文件布局

```
/opt/<project_name>/
├── bin              # 主二进制（chmod 0755，归属 <project_name>:<project_name>）
└── env              # 环境变量文件（K=V 每行）

/etc/systemd/system/<project_name>.service   # systemd unit 文件（自动生成，0644）
```

`/etc/systemd/system/<project_name>.service` 由本服务自动生成，结构极简：

```ini
[Unit]
Description=managed by debian-systemd-rest
After=network.target

[Service]
Type=simple
ExecStart=/opt/myapi/bin
User=myapi
Group=myapi
EnvironmentFile=-/opt/myapi/env
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
```

## API

BaseURL = `/api/v1/project`

### 路由总表

| 方法 | 路径 | 功能 |
|------|------|------|
| `GET` | `/api/v1/project` | 列表 |
| `GET` | `/api/v1/project/{name}` | 详情 |
| `POST` | `/api/v1/project` | 创建 |
| `PUT` | `/api/v1/project/{name}` | 部分更新（`bin_url?`、`env?`） |
| `DELETE` | `/api/v1/project/{name}` | 删除 |
| `POST` | `/api/v1/project/{name}/start` | 启动 |
| `POST` | `/api/v1/project/{name}/stop` | 停止 |
| `POST` | `/api/v1/project/{name}/restart` | 重启 |

### 统一响应

```json
{ "code": 200, "message": "success", "data": { ... } }
```

错误：

```json
{ "code": 404, "message": "Not Found", "error": "project not found" }
```

### 鉴权

通过 `SERVICE_MANAGER_TOKEN` 环境变量启用：

| 状态 | 行为 |
|------|------|
| 未设置 | `[WARN] authentication is DISABLED`，所有请求放行 |
| 已设置 | 所有非 `OPTIONS` 请求必须带正确 `X-API-Token`，否则 401 |

```sh
curl -H "X-API-Token: $TOKEN" http://127.0.0.1:19080/api/v1/project
```

### 错误码

| HTTP | 触发条件 |
|------|----------|
| 200  | 成功 |
| 201  | 创建成功 |
| 204  | 删除成功 |
| 400  | JSON 解析失败、字段缺失、name/bin_url 非法、update 时未提供任何字段 |
| 401  | token 缺失或不匹配 |
| 404  | 项目不存在 |
| 409  | 创建时项目已存在 |
| 500  | 下载失败、文件 I/O、`systemctl` 失败、用户/组创建失败 |

### 资源限制

| 项 | 限制 |
|----|------|
| JSON 请求体 | 1 MB |
| `bin_url` 协议 | 仅 `http://` `https://` |
| `bin_url` 超时 | 2 min |
| `bin_url` 大小 | 50 MB |
| `project_name` | 正则 `^[a-zA-Z0-9_-]+$` |
| `env` key | 正则 `^[A-Za-z_][A-Za-z0-9_]*$` |

### `GET /api/v1/project`

列出 `/etc/systemd/system/` 下所有 `.service` 文件对应的项目（自动排除 `debian-systemd-rest` 自身）。

```json
{
  "code": 200,
  "message": "success",
  "data": [
    { "name": "myapi", "status": "started", "enabled": true, "env": { "PORT": "8080" } }
  ]
}
```

字段：
- `status`：`started` / `stopped` / `crashed` / `unknown`
- `enabled`：是否开机自启（`systemctl is-enabled`）
- `env`：从 `/opt/<name>/env` 解析的 K=V

### `GET /api/v1/project/{name}`

获取单个项目详情。

```json
{
  "code": 200,
  "message": "success",
  "data": {
    "name": "myapi",
    "status": "started",
    "enabled": true,
    "env": { "PORT": "8080", "DB_URL": "postgres://..." }
  }
}
```

错误：400（非法 name）/ 404（不存在）

### `POST /api/v1/project` ⭐

创建项目。

请求体：

```json
{
  "project_name": "myapi",
  "bin_url":      "https://github.com/me/myapi/releases/latest/download/myapi-linux-amd64",
  "env": {
    "PORT":      "8080",
    "DB_URL":    "postgres://localhost/mydb",
    "LOG_LEVEL": "info"
  }
}
```

| 字段 | 必填 | 说明 |
|------|------|------|
| `project_name` | 是 | 项目名（也是系统用户名 / 组名） |
| `bin_url` | 是 | 仅 http/https；≤50MB；≤2min |
| `env` | 否 | K=V 映射，key 须匹配 `^[A-Za-z_][A-Za-z0-9_]*$` |

服务器行为：

```
1. 校验 name 正则
2. projectExists → 409
3. mkdir -p /opt/<name>
4. ensureProjectUser(<name>)  // 幂等
5. downloadBinary(bin_url, /opt/<name>/bin)  // 临时文件 → atomic rename
6. chmod 0755 /opt/<name>/bin
7. writeEnvFile(/opt/<name>/env, env)
8. writeServiceScript(<name>)  → /etc/systemd/system/<name>.service + daemon-reload
9. chownProjectDir(/opt/<name>, <name>, <name>)  // 0750
10. systemctl enable <name>
11. systemctl start <name>
12. 201 Created
```

```sh
curl -X POST http://127.0.0.1:8080/api/v1/project \
  -H "X-API-Token: $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "project_name": "myapi",
    "bin_url":      "https://example.com/myapi",
    "env": { "PORT": "8080" }
  }'
```

### `PUT /api/v1/project/{name}`

**部分更新**：提供哪个字段就更新哪个。更新后自动 stop → start。

请求体（所有字段可选，但**至少一个**）：

```json
{
  "bin_url": "https://example.com/myapi-v2",
  "env":     { "PORT": "9090", "LOG_LEVEL": "debug" }
}
```

```sh
# 只改 env
curl -X PUT http://127.0.0.1:8080/api/v1/project/myapi \
  -H "X-API-Token: $TOKEN" -H "Content-Type: application/json" \
  -d '{ "env": { "PORT": "9090" } }'

# 只换二进制
curl -X PUT http://127.0.0.1:8080/api/v1/project/myapi \
  -H "X-API-Token: $TOKEN" -H "Content-Type: application/json" \
  -d '{ "bin_url": "https://example.com/myapi-v2" }'
```

### `DELETE /api/v1/project/{name}`

停用并删除。

1. `systemctl stop <name>`（忽略错误）
2. `systemctl disable <name>`（禁用开机自启）
3. `os.Remove(/etc/systemd/system/<name>.service)` + `daemon-reload`
4. `os.RemoveAll(/opt/<name>)`（清理部署目录）

**注意**：**不**删除 nologin 系统用户/组（运维手动 `deluser` / `delgroup`）。

响应 204 No Content（无 Body）。

### `POST /api/v1/project/{name}/start` / `stop` / `restart`

```sh
curl -X POST -H "X-API-Token: $TOKEN" \
  http://127.0.0.1:8080/api/v1/project/myapi/start
```

```sh
curl -X POST -H "X-API-Token: $TOKEN" \
  http://127.0.0.1:8080/api/v1/project/myapi/stop
```

```sh
curl -X POST -H "X-API-Token: $TOKEN" \
  http://127.0.0.1:8080/api/v1/project/myapi/restart
```

`restart` 在 stopped 状态下也会启动（systemd 行为）。

### env 文件格式

```sh
# comment
KEY=value
KEY2=value with spaces
EMPTY=
```

写入前 key 校验：`^[A-Za-z_][A-Za-z0-9_]*$`。

### systemd unit 模板

`/etc/systemd/system/<name>.service` 由本服务自动生成：

```ini
[Unit]
Description=managed by debian-systemd-rest
After=network.target

[Service]
Type=simple
ExecStart=/opt/myapi/bin
User=myapi
Group=myapi
EnvironmentFile=-/opt/myapi/env
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
```

`EnvironmentFile=-/opt/myapi/env` 中 `-` 前缀表示文件不存在时不报错。systemd 以 `User` 指定的用户身份运行进程，进程自动继承 `EnvironmentFile` 中的变量。

### CORS

```
Access-Control-Allow-Origin: *
Access-Control-Allow-Methods: GET, POST, PUT, DELETE, OPTIONS
Access-Control-Allow-Headers: Content-Type, X-API-Token
Access-Control-Expose-Headers: X-API-Token
```

### 完整 deploy 脚本

```sh
#!/usr/bin/env sh
set -eu
TOKEN="${SERVICE_MANAGER_TOKEN:-}"
HOST="${HOST:-http://127.0.0.1:8080}"
NAME="${1:?usage: deploy.sh <name> <bin_url> [env_json]}"
URL="${2:?usage: deploy.sh <name> <bin_url> [env_json]}"
ENV_JSON="${3:-{\}}"

curl -fsS -X POST "$HOST/api/v1/project" \
  -H "X-API-Token: $TOKEN" \
  -H "Content-Type: application/json" \
  -d "$(printf '{"project_name":"%s","bin_url":"%s","env":%s}' "$NAME" "$URL" "$ENV_JSON")"
```

## 配置

通过环境变量：

| 变量 | 默认 | 说明 |
|------|------|------|
| `SERVICE_MANAGER_TOKEN` | （空） | 启用鉴权。未设置时所有请求放行（dev 模式） |
| `LISTEN_ADDR` | `:8080` | 监听地址（运行时读环境变量） |

## 安全

| 项 | 限制 |
|---|---|
| bin_url 协议 | 仅 `http://` `https://` |
| bin_url 超时 | 2 min |
| bin_url 大小 | 50 MB |
| 用户隔离 | 每服务独立 nologin 用户，目录权限 `0750` |
| 鉴权 | `subtle.ConstantTimeCompare` 防侧信道 |

⚠️ **必须以 root 身份运行**（操作 `/etc/systemd/system` 与 `systemctl` 命令）。务必设置 `SERVICE_MANAGER_TOKEN`，并通过防火墙 / 仅监听 127.0.0.1 做纵深防御。

## 源码编译

需求：Go 1.22+

```sh
go build -o debian-systemd-rest .
sudo ./debian-systemd-rest
```

## 开发

```sh
go vet ./...
# 编译（Debian x86_64）
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o debian-systemd-rest .
```

### 目录结构

```
debian-systemd-rest/
├── main.go        # 入口、路由、cors+auth、优雅关闭
├── auth.go        # X-API-Token 中间件
├── service.go     # systemctl 封装、文件 I/O、用户/组、chown
├── project.go     # 项目生命周期 + downloadBinary + renderInitScript
├── utils.go       # Response 统一格式 + name 正则
├── install.sh
└── .github/workflows/release.yml
```

## 路线图

- 进程日志查看
- 资源占用查看
- 多版本回滚

## License

MIT
