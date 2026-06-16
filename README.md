# SceneMint

SceneMint 是轻量 AI 图像生成产品，支持文字描述、参考图和提示词增强，快速把灵感变成画面。

后端为 Go（Echo v5）单服务，同源提供 `/api` 接口与前端静态资源；前端为 Astro + React，构建产物落在 `web/dist`，由 Go 服务直接托管。额度数据使用本地 bbolt（默认 `data/quota.db`），无外部数据库依赖。

---

## 功能特性

- **文生图 / 图生图**：支持纯文字描述，或上传参考图（≤10MB）做编辑生成。
- **提示词增强**：基于上游 ChatGPT 兼容接口的流式（SSE）润色，支持 `details` / `creative` 两种方向。
- **额度系统**：按浏览器指纹识别用户，每日签到发放额度，生成失败自动退还。
- **安全防护**：CSRF 双 Token 校验、同源来源校验、安全响应头、请求体大小限制。
- **单二进制部署**：前端构建产物内嵌进 Go 运行目录，一份产物即可上线。

---

## 技术栈

| 层 | 技术 |
| --- | --- |
| 后端 | Go 1.26、Echo v5、`sunls24/gox`（server envelope / network / openai）、bbolt |
| 前端 | Astro 6、React 19、Tailwind v4、Base UI / shadcn、nanostores、Bun |
| 上游 | 兼容 OpenAI 协议的图像任务 API（`gpt-image-2`）与对话 API（`gpt-5.5`） |
| 部署 | 多阶段 Dockerfile（bun 构建前端 → go 构建后端 → alpine 运行） |

---

## 架构概览

### 目录结构

```
scenemint/
├── cmd/main.go              # 入口，启动 internal.App
├── internal/
│   ├── app.go               # 组装配置、额度库、图像客户端、路由并启动 HTTP 服务
│   ├── config/config.go     # 环境变量解析（caarlos0/env）
│   ├── router/route.go      # /api 路由与中间件挂载
│   ├── handler/status.go    # /api/status 健康检查
│   ├── image/               # 图像生成 / 编辑 / 任务轮询 / 图片代理 / 提示词增强
│   ├── quota/               # bbolt 额度存储、签到、扣费、退款
│   └── security/            # CSRF、同源校验、安全头、会话
├── web/                     # Astro 前端
│   ├── src/
│   │   ├── pages/index.astro
│   │   ├── components/      # ImageGenerator island + image-generator/* 子组件
│   │   └── lib/             # http.ts(CSRF/封装)、fingerprint、history、openaiStream
│   └── astro.config.mjs     # dev 模式代理 /api -> 127.0.0.1:3000
├── Dockerfile               # 多阶段构建
├── Makefile                 # test / web-build
└── .env.example             # 环境变量样板
```

### 请求处理流程

1. 浏览器加载页面后，前端先调用 `GET /api/session` 拿到 CSRF Token（写入 `_scenemint_csrf` HttpOnly Cookie）。
2. 用户提交生成请求，前端在 `POST` 头里带上 `X-CSRF-Token`，服务端比对 Cookie 与 Header。
3. `POST /api/images/generate` 先扣额度（`quota.Spend`），再向上游提交图像任务；任务提交失败会自动 `Refund`。
4. 前端通过 `GET /api/images/tasks/:id` 轮询任务状态，完成后经 `GET /api/images/tasks/:id/image` 代理回源（图片带一年 immutable 缓存）。
5. 提示词增强走 `POST /api/prompts/enhance`，后端以 `text/event-stream` 透传上游 SSE。

### 运行时拓扑

```
浏览器 ──> SceneMint (Go :3000)
              │  /api/*   -> Echo handler
              │  其他路径 -> web/dist 静态文件
              │
              └─> 上游 ChatGPT2API (BASE_URL)
                      /v1/chat/completions        提示词增强 (流式)
                      /api/image-tasks/generations 文生图
                      /api/image-tasks/edits       图生图
                      /api/image-tasks?ids=        任务查询
```

---

## 环境配置

复制 `.env.example` 为 `.env`（或直接在 shell / 容器中导出）：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HOST` | `127.0.0.1` | 监听地址（容器内通常设为 `0.0.0.0`） |
| `PORT` | `3000` | 监听端口 |
| `CHATGPT2API_BASE_URL` | — | 上游兼容 OpenAI 协议的根地址（如 `http://127.0.0.1:3200/v1`） |
| `CHATGPT2API_API_KEY` | — | 上游接口密钥 |
| `CHATGPT2API_IMAGE_MODEL` | `gpt-image-2` | 图像生成模型 |
| `CHATGPT2API_PROMPT_MODEL` | `gpt-5.5` | 提示词增强使用的对话模型 |
| `SECURITY_SECURE_COOKIES` | `false` | 是否启用 Secure Cookie（HTTPS 部署时设 `true`） |

> 启动时若 `CHATGPT2API_BASE_URL` 或 `CHATGPT2API_API_KEY` 为空，相关接口会返回明确的配置错误，服务本身仍可启动并托管前端。

---

## 开发

前端开发服务器与后端需分别运行。Astro dev 会把 `/api` 反向代理到本地后端（见 `astro.config.mjs`）。

```sh
# 1) 安装前端依赖
cd web
bun install

# 2) 终端 A：启动后端（监听 127.0.0.1:3000）
cd ..
go run ./cmd

# 3) 终端 B：启动前端 dev server（默认 4321 端口，/api 代理到 3000）
cd web
bun run dev
```

打开 Astro 提示的本地地址即可。前端改动热更新，后端改动需重启 `go run ./cmd`。

---

## 编译构建

前端先构建到 `web/dist`，后端运行时会以 `web/dist` 为静态站点根目录（路径写死在 `internal/app.go` 的 `srv.Echo.Static("/", "web/dist")`），因此**两者必须同处一个工作目录**。

```sh
# 构建前端
cd web && bun run build && cd ..

# 编译后端（产出当前平台的二进制 scenemint）
go build -o scenemint ./cmd
```

或直接用 Makefile 的目标：

```sh
make web-build   # 只构建前端
make test        # go test ./...
```

---

## 启动

### 本地二进制

确保 `web/dist` 与二进制在同一目录，并导出环境变量后运行：

```sh
# Windows cmd
set CHATGPT2API_BASE_URL=http://127.0.0.1:3200/v1
set CHATGPT2API_API_KEY=sk-xxxx
scenemint.exe

# Linux/macOS
export CHATGPT2API_BASE_URL=http://127.0.0.1:3200/v1
export CHATGPT2API_API_KEY=sk-xxxx
./scenemint
```

默认监听 `127.0.0.1:3000`，访问 `http://127.0.0.1:3000`。额度数据写入运行目录下的 `data/quota.db`。

### Docker

仓库自带多阶段 `Dockerfile`，一行构建镜像：

```sh
docker build -t scenemint .
docker run --rm -p 3000:3000 \
  -e HOST=0.0.0.0 \
  -e CHATGPT2API_BASE_URL=http://host.docker.internal:3200/v1 \
  -e CHATGPT2API_API_KEY=sk-xxxx \
  -v scenemint-data:/app/data \
  scenemint
```

镜像以非 root 用户 `scenemint` 运行，前端产物位于 `/app/web/dist`，额度库落于 `/app/data/quota.db`（建议挂载 volume 持久化）。

---

## API 接口

所有 `/api` 路由统一经同源来源校验；写接口额外校验 CSRF（Cookie `_scenemint_csrf` ↔ 请求头 `X-CSRF-Token`）。响应体遵循 `gox/server` envelope：`{ code, message, data? }`，`code === 0` 表示成功。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/session` | 获取/刷新 CSRF Token |
| GET | `/api/status` | 健康检查，返回 `{status:"ok"}` |
| POST | `/api/quota/status` | 查询当前指纹额度与今日是否签到 |
| POST | `/api/quota/check-in` | 每日签到，发放 `DailyGrant` 张额度（上限 `BalanceCap`） |
| POST | `/api/prompts/enhance` | 流式增强提示词（`text/event-stream`） |
| POST | `/api/images/generate` | 提交文生图 / 图生图任务（JSON 或 multipart） |
| GET | `/api/images/tasks/:id` | 查询任务状态与结果 |
| GET | `/api/images/tasks/:id/image` | 代理下载已完成任务的图片 |

额度常量定义于 `internal/quota/store.go`：每日发放 `DailyGrant = 10`，余额上限 `BalanceCap = 100`。

---

## 验证

最小相关检查：

```sh
go test ./...
cd web && bun run build
```

---

## 约定

- 后端 API 错误响应沿用 `gox/server` envelope，新增接口请使用 `server.Wrap` / `WrapResp` / `WrapReplyResp`。
- 前端沿用现有 Astro React island、Tailwind、shadcn/Base UI 风格，状态用 nanostores。
- 额度只使用 bbolt，不要引入 SQLite 或其他数据库。
- 变更保持小而直接，提交信息使用 Conventional Commits（`type(scope): summary`）。
