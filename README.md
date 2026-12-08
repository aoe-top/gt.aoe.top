# GlossTrainer 官网

Go 服务提供中文作品目录、版本下载、可索引的页面元信息和 MCP。React 18、Vite、React Router 和 TanStack Query 实现访客界面。PostgreSQL 持久化作品、版本、统计与上传文件。

## 本地启动

在项目根目录生成本机配置并启动。首次运行时执行前两行，保留生成的 `.env` 以便后续启动继续连接同一数据库。

```sh
umask 077
test -f .env || (printf 'POSTGRES_PASSWORD=%s\nMCP_TOKEN=%s\n' "$(openssl rand -hex 32)" "$(openssl rand -hex 32)" > .env)
docker compose up -d --build --wait
```

浏览器打开 `http://127.0.0.1:8080`。默认端口只监听回环地址。生产反向代理应保留 Host、终止 HTTPS，并将 SITE_URL 设为站点的公开源地址，用于 canonical、Open Graph、robots.txt 和 sitemap.xml。首次建库时从仓库中的发布快照导入，重启会保留后续编辑及删除。

### 开发与测试

```sh
docker compose up -d --wait db
(cd web && yarn install --frozen-lockfile && yarn build)
set -a
. ./.env
set +a
export DATABASE_URL="postgres://gloss:${POSTGRES_PASSWORD}@127.0.0.1:${POSTGRES_PORT:-55437}/glosstrainer?sslmode=disable"
go run .
```

另一个终端运行 `yarn --cwd web dev` 开启热更新。Go 默认监听 `127.0.0.1:8080`，从 `web/dist` 提供构建产物。可用 `LISTEN_ADDR` 和 `WEB_DIST` 覆盖。上述 URL 示例适用于自动生成的十六进制密码。已有数据库可以设置 DATABASE_URL 或标准 PostgreSQL 连接环境变量。

```sh
TEST_DATABASE_URL="$DATABASE_URL" go test ./...
go vet ./...
yarn --cwd web build
```

数据库集成测试在指定数据库的独立临时 schema 中运行，测试账户需要建 schema 权限。

## 发布网站与生产部署

在 **aoe-top/gt.aoe.top** 发布 GitHub Release 会触发 [.github/workflows/release.yml](.github/workflows/release.yml)。工作流针对 Release 指向的提交运行 Go 检查和 PostgreSQL 集成测试，通过后构建前端和 Linux amd64、arm64 镜像，发布到 `ghcr.io/aoe-top/gt.aoe.top`，附带构建来源和 SBOM。建议使用 `v1.2.3` 形式的版本号。预发布请在 GitHub 勾选 **Set as a pre-release**。预发布生成版本镜像，正式发布还会更新 `latest` 并通过 SSH 部署对应的镜像摘要。同一仓库的多个版本共用 `buildcache`，首次发布会完整写入构建缓存。

### 生产服务器准备

1. 在 `124.223.13.120` 上准备 Linux、Docker Engine、Compose v2、Bash、curl 和 flock。部署用户需要能运行 Docker、读写部署目录，并使用自己的 SSH 公钥登录。已有站点应使用原来的 Compose 目录和项目名，以继续挂载原 PostgreSQL 卷。
2. 在部署目录放置本仓库的 [compose.yaml](compose.yaml) 和私有 `.env`。首次安装填写 `POSTGRES_PASSWORD`、`MCP_TOKEN` 以及需要使用的 `GITHUB_WEBHOOK_SECRET`，设置 `SITE_URL=https://gt.aoe.top`。已有站点保留原配置和数据库密码。服务器使用发布镜像启动，后续变更 Compose 配置时需同步该文件。
3. 在服务器管理面板为 `gt.aoe.top` 配置 HTTPS 反向代理，上游填 `http://127.0.0.1:8080`，自定义 `SITE_PORT` 时相应修改。面板的 39196 是管理端口。此工作流使用单独的 SSH 端口。
4. 让部署用户拥有镜像拉取权限。若 GHCR 包为私有，可先使用具有 `read:packages` 权限的凭据在服务器执行 `docker login ghcr.io --username <用户名> --password-stdin`。

### GitHub 环境配置

在仓库 **Settings → Environments → production** 配置变量和密钥。

| 名称 | 类型 | 值 |
| --- | --- | --- |
| `DEPLOY_HOST` | Variable，可选 | 默认 `124.223.13.120` |
| `DEPLOY_PORT` | Variable，可选 | 默认 `22`，使用实际 SSH 端口 |
| `DEPLOY_USER` | Variable | 已配置公钥的部署用户 |
| `DEPLOY_DIR` | Variable | Compose 目录的绝对路径，例如 `/srv/glosstrainer` |
| `DEPLOY_SSH_KEY` | Secret | 对应的部署专用 SSH 私钥，用于非交互登录 |
| `DEPLOY_KNOWN_HOSTS` | Secret | 经服务器控制台核实的 OpenSSH known_hosts 记录。自定义端口时主机部分写作 `[124.223.13.120]:端口` |

部署时 [scripts/deploy-release.sh](scripts/deploy-release.sh) 先拉取指定摘要，等待 PostgreSQL 就绪，替换网站容器，再通过绑定端口读取 `/api/works`。检查通过后，将 `SITE_IMAGE` 原子写入服务器的 `.env`。切换失败时尝试恢复原网站镜像并再次检查。首次部署失败会移除失败的网站容器。数据库迁移和业务数据独立于容器回退。服务器启动后的镜像和日志可分别用 `docker compose images site` 和 `docker compose logs site` 查看。

## GitHub Release Webhook

`POST /webhooks/github` 接收 `GlossMod/GlossTrainer` 仓库的 Release 事件。收到签名通知后，网站按 Release ID 向 GitHub 查询当前公开状态，再更新 PostgreSQL。作品页和下载页在下次读取时显示更新后的版本、说明、大小和下载链接。

1. 给服务器设置独立的 `GITHUB_WEBHOOK_SECRET`。使用 Docker Compose 且已有私有 `.env` 时，可在项目目录运行以下命令生成密钥。已填写的密钥应保留。
   
   ```sh
   grep -q '^GITHUB_WEBHOOK_SECRET=.' .env || (umask 077; printf '\nGITHUB_WEBHOOK_SECRET=%s\n' "$(openssl rand -hex 32)" >> .env)
   docker compose up -d --build --wait site
   ```

2. 将公网 HTTPS 的 `/webhooks/github` 转发到该服务，并允许服务访问 `api.github.com`。在 GitHub 仓库的 **Settings → Webhooks → Add webhook** 中填写下表，保存后到 **Recent deliveries** 查看 `ping` 是否返回 204。

   | 设置 | 值 |
   | --- | --- |
   | Payload URL | `https://gt.aoe.top/webhooks/github`（按实际部署域名调整） |
   | Content type | `application/json` |
   | Secret | 与服务端 `GITHUB_WEBHOOK_SECRET` 相同的值 |
   | SSL verification | Enable |
   | Events | Let me select individual events → Releases |
   | Active | 勾选 |

3. 按仓库现有发布流程先上传安装包再公开 Release。网站识别 `BlackMythWukong`、`PhantomBladeZero`、`DnDG` 三个标签前缀，初始历史版本也已按 GitHub Release ID 关联。正式版选取名称为 `GlossTrainer-<游戏>-<版本>-win64.zip` 的已上传文件。仅上传附件后如未触发 Release 事件，可编辑并保存发布说明来触发同步。
4. 转为预发布、撤回、删除或移除匹配安装包后，会移除该 GitHub 版本的下载条目。重复投递不会重复写入。作品介绍、图片、统计及手工上传的独立版本继续由站点维护。若版本号和手工条目冲突，接收端返回 409，管理员核对后可重新投递。
5. 失败的请求会在日志中记录投递 ID。恢复网络或解决版本冲突后，在 GitHub **Recent deliveries → Redeliver** 重送失败事件。未配置密钥时接收端返回 404。该模式只响应推送，启用前错过的发布需另行补录。

## MCP 接入

在支持 Streamable HTTP 的 MCP 客户端中配置以下连接。管理密钥从运行服务的环境变量或私有 `.env` 读取。

| 用途 | URL | 身份验证 |
| --- | --- | --- |
| 管理 | `http://127.0.0.1:8080/mcp` | HTTP 头 `Authorization: Bearer <MCP_TOKEN>` |
| 访客点赞 | `http://127.0.0.1:8080/mcp/public` | 匿名访客 cookie，同一浏览器对同一作品重复点赞只计一次 |

两端均支持 MCP 的 `initialize`、`tools/list`、`tools/call`。管理端在密钥为空时返回 404。浏览器前端仅连接访客 MCP，密钥保留在服务与管理客户端。

| 管理任务 | 工具 |
| --- | --- |
| 读取和编辑首页文案、主图、作者资料 | `get_site_profile`、`save_site_profile` |
| 查看作品和草稿 | `list_works`、`get_work` |
| 新建草稿或替换作品内容 | `save_work` |
| 发布、下架、删除作品 | `set_work_published`、`delete_work` |
| 添加、更新、删除版本 | `save_release`、`delete_release` |
| 上传、列出、删除文件 | `upload_asset`、`list_assets`、`delete_asset` |

发布流程如下。

1. 使用 `upload_asset` 上传封面或安装包。参数为 `filename` 和 `base64`。返回的 `url` 可用于封面、图集或版本下载。图片上限 8 MiB，其他文件上限 32 MiB。较大的安装包可在版本中填写 GitHub Releases 等 HTTPS 下载地址。
2. 使用 `save_work` 传入稳定的 `slug` 与完整 `content`。内容字段包括 `title`、`englishTitle`、`category`、`summary`、`description`、`platform`、`cover`、`gallery`、`features`、`instructions`，最后三项为字符串数组。
3. 使用 `save_release` 传入 `slug` 与 `release` 对象。版本字段包括 `version`、`publishedAt`（RFC 3339）、`sizeBytes`、`notes`、`url`。同一作品的同名版本可以更新。
4. 使用 `set_work_published` 传入 `{"slug":"example","published":true}` 发布。下架时设为 false。修改已发布作品会直接反映到官网。文件有草稿、作品或版本引用时，管理端会阻止删除。

使用 `get_site_profile` 读取 `heroDescription`、`heroImage`、`authorName`、`authorBio` 与 `authorAvatar`，`save_site_profile` 可整组更新首页资料。上传后被首页引用的图像可公开读取。

访客工具 `like_work` 接受 `{"slug":"作品标识"}`，返回 `likes` 和 `liked`。公开读取入口为 `GET /api/site-profile`、`GET /api/works` 和 `GET /api/works/{slug}`，下载入口 `GET /api/downloads/{id}` 记录计数并转向相应发布文件。

## 设计和数据

[Stitch 设计项目](https://stitch.google.com/projects/2548429170938399601) · [设计规范](DESIGN.md) · [初始作品与版本](seed/catalog.json) · [GlossTrainer 官方发布记录](https://github.com/GlossMod/GlossTrainer/releases)

## 1Panel 续签后同步到腾讯云

服务器用独立的 `onepanel-ssl-sync` 程序处理证书，网站容器无需访问私钥。两条 1Panel 证书记录各自推送到私有目录，再用申请成功后的脚本启动对应 systemd 服务。

| 1Panel 证书 | 推送目录 | 申请证书之后执行脚本 |
| --- | --- | --- |
| `*.aoe.top` | `/var/lib/onepanel-ssl-sync/aoe.top` | `systemctl start --no-block onepanel-ssl-sync@aoe.top.service` |
| `*.glossmod.com`、`glossmod.com` | `/var/lib/onepanel-ssl-sync/glossmod.com` | `systemctl start --no-block onepanel-ssl-sync@glossmod.com.service` |

在 Linux amd64 主机上重装时，将以下命令生成的目录复制到服务器，并在其中以 root 执行 `sh install.sh`。其他架构需要相应调整 `GOARCH`。

```sh
build_dir=$(mktemp -d)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$build_dir/onepanel-ssl-sync" ./cmd/ssl-sync
cp scripts/ssl-sync/install.sh scripts/ssl-sync/onepanel-ssl-sync@.service "$build_dir/"
```

服务从 root 专用的 `/etc/onepanel-ssl-sync/credentials.env` 读取 `TENCENTCLOUD_SECRET_ID` 和 `TENCENTCLOUD_SECRET_KEY`，文件权限为 0600。在腾讯云 CAM 中使用专用编程身份，策略 `OnePanelSSLSync` 将请求来源限制为服务器出口 `124.223.13.120/32`。迁移主机时同步调整来源 IP。首次同步需要在对应推送目录内备好该记录正式签发的 `fullchain.pem` 和 `privkey.pem`。

同步先验证证书链、有效期、私钥配对和域名，再按证书指纹查询并复用腾讯云已有记录。CDN 按域名查询，匹配已启用 HTTPS 的在线域名，保留 HTTPS 计费开关，并复查部署任务及域名绑定。其他云产品按腾讯云 SSL 可查询的旧证书关联和地域更新。单层通配符只匹配一层子域名。混合其他域名的旧证书、新于目标的证书以及腾讯云 SSL 无法盘点的自管实例，需要单独核对。单次任务失败由 systemd 在 30 分钟后重试。运维命令如下。

```sh
site=aoe.top  # 或 glossmod.com
dir=/var/lib/onepanel-ssl-sync/$site
# 预览证书与部署范围（以 root 运行）
set -a
. /etc/onepanel-ssl-sync/credentials.env
set +a
/usr/local/libexec/onepanel-ssl-sync -site "$site" -cert "$dir/fullchain.pem" -key "$dir/privkey.pem"
# 发起实际同步并查看结果
systemctl start --no-block "onepanel-ssl-sync@$site.service"
journalctl -u "onepanel-ssl-sync@$site.service" -n 80 --no-pager
```
