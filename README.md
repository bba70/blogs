# Blog

A personal blog system built with Go and React.

## Start with Docker

Docker and Docker Compose v2 are required. The startup script builds and starts the frontend, backend, and PostgreSQL together.

- Linux/macOS: `sh start.sh`
- Windows: run `start.bat`

The default site URL is `http://localhost:3000`. On first startup, `.env.example` is copied to `.env`.

Before starting the complete stack, configure the single-owner credentials in `.env`:

1. Set `AUTH_PASSWORD='your-own-password'` in the root `.env` (1–72 bytes). The backend generates a bcrypt hash at startup. Alternatively, generate a hash with `go run ./cmd/hashpass` and set `AUTH_PASSWORD_HASH`; a non-empty hash takes precedence, so clear it when switching to `AUTH_PASSWORD`. Keep `.env` private and out of Git. Use single quotes for literal `$` and `#` characters in Docker Compose.
2. Generate a random secret of at least 32 bytes (for example, `openssl rand -hex 32`) and set `AUTH_JWT_SECRET`.
3. Keep `AUTH_COOKIE_SECURE=false` only for local HTTP. Production HTTPS deployments must set it to `true` and list their exact origin in `AUTH_ALLOWED_ORIGINS`.

The author login page is available directly at `/login`; it is intentionally not linked from the public navigation.

After changing the password, restart the local Go backend. For Docker, run `docker compose up -d --build api` to apply configuration and code changes; `docker compose restart` alone does not reload environment variables. Both password options being empty, an invalid explicit hash, or a plaintext password longer than 72 bytes (when no hash is configured) prevents the backend from starting. Password changes do not revoke existing sessions; rotate `AUTH_JWT_SECRET` as well if you need everyone to log in again.

## Article covers

In the editor's left article card (above the writing area on smaller screens), upload, replace or remove a cover, then save the article. JPEG, PNG and GIF images up to 5MB are supported. Covers appear in the archive, article lists and article detail header; older archive entries can fall back to the first Markdown image.

Images are stored in `uploads/` under the repository root when running the backend from the root. Set `UPLOAD_DIR` to change the local storage directory. Docker Compose mounts `./uploads` into `/app/uploads`, so uploaded files survive container recreation. The directory is ignored by Git and the Docker build; back it up along with the database.

The upload endpoint requires author authentication. Uploaded images have public URLs and are not private draft attachments. Removing or replacing a cover removes its article reference; existing files are retained. Local storage implements a small storage interface that can later be replaced with object storage.

After updating an already running backend, restart it to load the upload routes and run the new cover-field migration. For Docker, rebuild using the usual startup script. Both platform scripts use the same Compose configuration.

## 本地 Markdown / 微信调试包导入

作者登录后访问 `/admin/import`，或使用作者菜单中的“导入”。支持 UTF-8 `.md` 和包含 `article.md`、`manifest.json`、`assets/` 的 v1 插件调试 ZIP。

流程是上传预检 → 检查标题、正文、图片和警告 → 确认 → 打开新的 article 草稿。预检不会创建文章；确认不会发表或覆盖现有文章。包内图片与封面转存为博客资源；外链图片须显式确认保留，服务端不会抓取任意外部地址。单独 Markdown 缺少相对图片时会阻断确认。

正文最多 2 MiB，包最多 50 MiB、100 个文件和 30 张图；图片沿用 5 MiB、2000 万像素及 JPEG/PNG/GIF 边界。预检一小时后失效，过期暂存数据定期清理；重复确认返回已有草稿。来源声明显示为未核实，不冒充已验证的公众号来源映射。

接口为 `POST /api/v1/imports/markdown/preview`（multipart `file`）、`POST /api/v1/imports/markdown/{id}/confirm`、`GET /api/v1/imports/markdown/{id}` 及受作者鉴权的预览图片接口。沿用现有作者 Cookie 与 OriginGuard，尚未提供 Android Bearer 登录。

同步任务、执行器与浏览器所有权代码仍在实施中；`SYNC_ENABLED` 默认关闭，独立 worker listener 只允许绑定 loopback/私网地址且必须使用独立凭据。本地 ZIP 导出与导入不依赖启用该 worker listener，不代表插件引擎、自动调度或服务器验收已完成。
## Notion 投稿（可选）

在 Notion 创建「博客稿件」数据库，添加名为「提交序号」的数字属性，初始留空或设为 0。再添加「提交到博客」数据库按钮，动作设为编辑当前行，把提交序号设为当前值加 1（空值按 0）。用一行测试稿连续点击两次，确认数字依次变成 1、2；请保持序号递增。

创建只读的 Notion 内部连接，把「博客稿件」数据库共享给它。在部署环境设置 `NOTION_TOKEN` 和 `NOTION_DATA_SOURCE_ID`（复制该数据库的数据源 ID），重启 API 服务。两个变量都留空时关闭采集。服务启动时检查一次，此后每五分钟检查一次，读取检查时的最新全文；同一轮询间隔内多次点击会合并为最新序号。

登录博客后，在作者菜单的「Notion 同步」查看结果。首次投稿创建文章草稿，可在编辑页选择随笔或文章并发布。再次提交覆盖标题、正文和正文图片；博客保留网址、封面、摘要、标签和发布状态。图片须为可访问的 HTTPS JPEG、PNG 或 GIF，每张最多 5 MiB。遇到缺图或不完整内容，保留旧版，后台显示原因并在下次检查时重试。删除 Notion 页面不会撤下博文。
