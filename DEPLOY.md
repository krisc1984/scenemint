# SceneMint Linux 生产环境部署手册

## 1. 项目说明

SceneMint 是一个轻量图片生成站点：Go HTTP 后端 + Astro/React 前端。生产环境由 Go 服务同源提供 `/api` 和 `web/dist`。

额度数据使用本地 bbolt，默认路径为 `data/quota.db`，不要误引入 SQLite。

推荐生产架构：

```text
Nginx / Caddy
    ↓
SceneMint Go 服务：127.0.0.1:3000
    ↓
/api + web/dist
```

## 2. 服务器要求

推荐环境：

- Linux x86_64
- Ubuntu 22.04 / Debian 12 / CentOS Stream
- Go 1.24+
- Bun
- Nginx 或 Caddy
- systemd

检查环境：

```bash
go version
bun --version
nginx -v
systemctl --version
```

## 3. 创建部署目录

推荐部署到 `/opt/scenemint`：

```bash
sudo mkdir -p /opt/scenemint
sudo chown -R $USER:$USER /opt/scenemint
cd /opt/scenemint
git clone <你的仓库地址> .
```

也可以在本地构建后，把项目文件和构建产物同步到 `/opt/scenemint`。

## 4. 配置生产环境变量

当前程序本身不自动读取项目根目录 `.env` 文件。生产环境推荐使用 systemd 的 `EnvironmentFile` 加载环境变量。

创建环境变量文件：

```bash
sudo mkdir -p /etc/scenemint
sudo nano /etc/scenemint/scenemint.env
```

写入：

```env
HOST=127.0.0.1
PORT=3000

CHATGPT2API_BASE_URL=https://apihub.agnes-ai.com
CHATGPT2API_API_KEY=你的_Agnes_API_Key
CHATGPT2API_IMAGE_MODEL=agnes-image-2.1-flash
CHATGPT2API_PROMPT_MODEL=agnes-2.0-flash

SECURITY_SECURE_COOKIES=true
```

变量说明：

| 变量 | 说明 |
| --- | --- |
| `HOST` | 后端监听地址，生产推荐 `127.0.0.1` |
| `PORT` | 后端端口，默认 `3000` |
| `CHATGPT2API_BASE_URL` | Agnes API 地址 |
| `CHATGPT2API_API_KEY` | Agnes API Key |
| `CHATGPT2API_IMAGE_MODEL` | 生图模型 |
| `CHATGPT2API_PROMPT_MODEL` | 提示词增强模型 |
| `SECURITY_SECURE_COOKIES` | HTTPS 环境建议为 `true` |

限制权限：

```bash
sudo chmod 600 /etc/scenemint/scenemint.env
```

## 5. 构建前端

```bash
cd /opt/scenemint/web
bun install
bun run build
```

构建成功后会生成：

```text
/opt/scenemint/web/dist
```

## 6. 构建后端

```bash
cd /opt/scenemint
go test ./...
go build -o scenemint ./cmd
```

确认二进制存在：

```bash
ls -lh /opt/scenemint/scenemint
```

## 7. 准备数据目录

SceneMint 使用本地 bbolt 保存额度数据，默认路径为 `data/quota.db`。

```bash
mkdir -p /opt/scenemint/data
```

建议创建专用运行用户：

```bash
sudo useradd --system --home /opt/scenemint --shell /usr/sbin/nologin scenemint
sudo chown -R scenemint:scenemint /opt/scenemint
```

如果不创建专用用户，后续 systemd 服务里的 `User` 和 `Group` 需要改成实际运行用户。

## 8. 配置 systemd 服务

创建服务文件：

```bash
sudo nano /etc/systemd/system/scenemint.service
```

写入：

```ini
[Unit]
Description=SceneMint Image Generation Service
After=network.target

[Service]
Type=simple
User=scenemint
Group=scenemint
WorkingDirectory=/opt/scenemint
EnvironmentFile=/etc/scenemint/scenemint.env
ExecStart=/opt/scenemint/scenemint
Restart=always
RestartSec=3

StandardOutput=journal
StandardError=journal

NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

加载并启动：

```bash
sudo systemctl daemon-reload
sudo systemctl enable scenemint
sudo systemctl start scenemint
```

查看状态：

```bash
sudo systemctl status scenemint
```

查看日志：

```bash
journalctl -u scenemint -f
```

## 9. 验证后端服务

本机检查：

```bash
curl http://127.0.0.1:3000/api/status
```

期望返回：

```json
{"code":0,"message":"ok","data":{"status":"ok"}}
```

确认端口监听：

```bash
ss -lntp | grep 3000
```

## 10. 配置 Nginx 反向代理

假设域名为 `scenemint.example.com`。

创建 Nginx 配置：

```bash
sudo nano /etc/nginx/sites-available/scenemint
```

写入：

```nginx
server {
    listen 80;
    server_name scenemint.example.com;

    client_max_body_size 20m;

    location / {
        proxy_pass http://127.0.0.1:3000;

        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        proxy_read_timeout 300s;
        proxy_send_timeout 300s;
    }
}
```

启用配置：

```bash
sudo ln -s /etc/nginx/sites-available/scenemint /etc/nginx/sites-enabled/scenemint
sudo nginx -t
sudo systemctl reload nginx
```

访问：

```text
http://scenemint.example.com
```

## 11. 配置 HTTPS

推荐使用 Certbot：

```bash
sudo apt install certbot python3-certbot-nginx
sudo certbot --nginx -d scenemint.example.com
```

完成后访问：

```text
https://scenemint.example.com
```

如果启用了 HTTPS，确认环境变量：

```env
SECURITY_SECURE_COOKIES=true
```

修改后重启：

```bash
sudo systemctl restart scenemint
```

## 12. Agnes 生图接口配置确认

生产环境应使用：

```env
CHATGPT2API_BASE_URL=https://apihub.agnes-ai.com
CHATGPT2API_IMAGE_MODEL=agnes-image-2.1-flash
CHATGPT2API_PROMPT_MODEL=agnes-2.0-flash
```

文生图和图生图都会请求：

```text
POST https://apihub.agnes-ai.com/v1/images/generations
```

图生图时，前端仍然上传 multipart 文件，后端会转换为 Data URI Base64 并提交给 Agnes：

```json
{
  "extra_body": {
    "response_format": "url",
    "image": [
      "data:image/png;base64,..."
    ]
  }
}
```

尺寸映射：

| 前端比例 | 上游像素尺寸 |
| --- | --- |
| `1:1` | `1024x1024` |
| `16:9` | `1280x720` |
| `9:16` | `720x1280` |

## 13. 发布更新流程

每次更新代码后，在服务器执行：

```bash
cd /opt/scenemint
git pull
```

构建前端：

```bash
cd /opt/scenemint/web
bun install
bun run build
```

构建后端：

```bash
cd /opt/scenemint
go test ./...
go build -o scenemint ./cmd
```

重启服务：

```bash
sudo systemctl restart scenemint
```

检查状态：

```bash
sudo systemctl status scenemint
curl http://127.0.0.1:3000/api/status
```

## 14. 常用运维命令

启动：

```bash
sudo systemctl start scenemint
```

停止：

```bash
sudo systemctl stop scenemint
```

重启：

```bash
sudo systemctl restart scenemint
```

查看状态：

```bash
sudo systemctl status scenemint
```

查看实时日志：

```bash
journalctl -u scenemint -f
```

查看最近 200 行日志：

```bash
journalctl -u scenemint -n 200
```

查看端口：

```bash
ss -lntp | grep 3000
```

## 15. 常见问题排查

### 15.1 还是发到了旧的 GPT 地址

原因通常是 systemd 加载了旧环境变量。

检查服务环境：

```bash
sudo systemctl show scenemint --property=Environment
```

检查环境文件：

```bash
sudo cat /etc/scenemint/scenemint.env
```

确认包含：

```env
CHATGPT2API_BASE_URL=https://apihub.agnes-ai.com
CHATGPT2API_IMAGE_MODEL=agnes-image-2.1-flash
```

修改后执行：

```bash
sudo systemctl daemon-reload
sudo systemctl restart scenemint
```

### 15.2 `.env` 改了但不生效

生产环境不要依赖项目根目录 `.env` 自动加载。应该使用 systemd：

```ini
EnvironmentFile=/etc/scenemint/scenemint.env
```

然后重启：

```bash
sudo systemctl restart scenemint
```

### 15.3 图生图失败

检查：

1. 上传文件是否超过限制。
2. Nginx 是否允许足够大的上传体积。
3. Agnes API Key 是否有效。
4. 日志中是否有上游错误。

Nginx 上传限制示例：

```nginx
client_max_body_size 20m;
```

查看日志：

```bash
journalctl -u scenemint -f
```

### 15.4 额度数据库无法写入

检查目录权限：

```bash
ls -ld /opt/scenemint/data
ls -lh /opt/scenemint/data/quota.db
```

修复：

```bash
sudo chown -R scenemint:scenemint /opt/scenemint/data
```

### 15.5 前端访问 404 或页面没更新

确认已构建前端：

```bash
ls -lh /opt/scenemint/web/dist
```

重新构建：

```bash
cd /opt/scenemint/web
bun run build
sudo systemctl restart scenemint
```

## 16. 推荐目录结构

```text
/opt/scenemint
├── scenemint
├── cmd/
├── internal/
├── web/
│   └── dist/
├── data/
│   └── quota.db
├── go.mod
└── go.sum

/etc/scenemint
└── scenemint.env

/etc/systemd/system
└── scenemint.service
```

## 17. 最小部署检查清单

上线前确认：

```bash
go test ./...
cd web && bun run build
cd /opt/scenemint && go build -o scenemint ./cmd
sudo systemctl restart scenemint
curl http://127.0.0.1:3000/api/status
journalctl -u scenemint -n 100
```

确认环境变量必须包含：

```env
CHATGPT2API_BASE_URL=https://apihub.agnes-ai.com
CHATGPT2API_IMAGE_MODEL=agnes-image-2.1-flash
```

至此，生产环境部署完成。
