# Bing16 发布服务 · 新机部署

需要 Git、Docker（含 Compose v2）、可访问 GitHub 和 Docker Hub 的网络。构建使用官方 Go 和 Alpine 镜像。仓库提供后端源码、构建文件和配置模板。前台仍由原站点部署，后端首次启动会克隆前端仓库 main 分支。

## 1. 下载部署分支

```sh
git clone --single-branch -b deploy/portable https://github.com/bingjiaqin/bing16Service.git
cd bing16Service
umask 077
mkdir -p secrets logs data
```

私有仓库需要先用有权读取后端仓库的 GitHub 账号登录 Git。运行时只需要以下三个本地文件。不要提交它们，也不要把旧机整个 SSH 目录或镜像上传到仓库。

| 文件 | 内容 |
|---|---|
| `.env` | 发布管理员的 GitHub 用户名和数字 ID，两个值必须对应同一账号 |
| `secrets/deploy_key` | 对前端仓库有写权限的专用 SSH 私钥，供容器非交互使用 |
| `secrets/lsky_token` | Lsky API 的纯令牌，不含 Bearer 前缀。不启用上传时创建空文件 |

## 2. 准备本地配置

从备份恢复这三个文件和 data 目录即可。首次配置时，先把下面的 YOUR_LOGIN 换成管理员用户名，运行后核对输出的 login 和 id，再写入 .env。

```sh
curl -fsS https://api.github.com/users/YOUR_LOGIN
```

```dotenv
BLOG_ADMIN=YOUR_LOGIN
BLOG_ADMIN_ID=YOUR_NUMERIC_ID
```

若没有可用私钥，在新机生成一把专用部署密钥。仅将公钥内容添加到[前端仓库的 Deploy keys](https://github.com/bingjiaqin/bing16/settings/keys)，勾选 Allow write access。不要覆盖已有私钥。该密钥仅用于 Git 拉取和推送，浏览器 OAuth Token 不需要写入配置。

```sh
ssh-keygen -t ed25519 -N '' -C bing16-publisher -f secrets/deploy_key
cat secrets/deploy_key.pub
```

## 3. 启动并验证

```sh
touch secrets/lsky_token
chmod 600 .env secrets/deploy_key secrets/lsky_token
docker compose up -d --build --wait
docker compose ps
curl -sS -o /dev/null -w '%{http_code}\\n' http://localhost:2399/healthz
curl -sS -o /dev/null -w '%{http_code}\\n' -X POST http://localhost:2399/blog/sslx
docker compose exec -T -w /root/bing16 api git status -sb
```

预期为 healthy、200、401 和 main 分支。首次构建会下载 Go 依赖，克隆前端仓库也需要时间。失败时查看 `docker compose logs --tail 50 api` 和 `logs/web_app.log`。容器通过 ssh.github.com 的 443 端口连接 GitHub，校验[官方 SSH 主机公钥](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/githubs-ssh-key-fingerprints)。GitHub API 必须可以通过 HTTPS 访问。

在旧机确认前端没有未提交或未推送的内容，再把 Lucky 的 blog 子规则后端切到新机的 2399 端口。保留原域名和 HTTPS 设置，跨域由 Go 服务处理。先停用旧机写入，避免两台同时发布。登录前台后首次真实发文时核对日志和 GitHub 提交。

## 维护

- 更新部署分支后运行 `git pull --ff-only && docker compose up -d --build --wait`。
- 前端工作区保存在 Compose 命名卷，普通 `docker compose down` 会保留。不要随意加 `-v`。
- 迁移只恢复 GitHub 上已推送的版本。日志和未推送的修改需另外备份。
- 默认监听 2399。与旧机服务在同一台机器试运行时，在 .env 中添加 `PUBLISH=127.0.0.1:12399` 并相应修改测试地址。

## 随想并发与恢复

单实例内所有 Git 写入路由共享互斥锁。请勿用多个实例同时挂载同一工作区。随想接口接受 JSON 字段 `data` 和可选的 `requestId`（16 到 80 个字母、数字、下划线或短横线）。每次新发布生成一个编号，原文重试必须复用该编号。

服务只快进到远端 main，通过临时 Git 索引仅提交随想文件。提交信息记录请求编号和正文摘要，重试时先查远端历史。同编号同正文返回成功，不再追加；同编号不同正文返回 409。若推送失败，会重新同步并最多再推一次。旧客户端未提供编号时不自动重推。保留发布提交历史才能持续识别旧请求。

503 表示结果尚未确认或 GitHub 不可用。先看 `docker compose logs --tail 50 api` 和 `docker compose exec -T -w /root/bing16 api git status -sb`。本地有未推送提交或随想文件有未提交修改时，先备份并处理差异，再用原草稿重试。不要通过强推或清空卷解决冲突。随想草稿由浏览器保存，服务不后台排队重发。

## 站长文章工作区

使用前台 GitHub 登录。/blog/admin/me 检查站长身份，/blog/drafts 管理私有草稿，读取和自动保存最多复用 45 秒的成功身份验证。发布、删除和上传重新验证。草稿版本冲突返回 409。编辑原文时会核对 Git 中的正文及元数据摘要。发布请求按草稿编号和版本去重，失败后先用原版本重试。Git 提交成功后仍需等待 Cloudflare 构建。

SQLite 数据库位于 data/blog.db，包含未公开正文、图片引用和发布记录。迁移时停止 API 后备份整个 data 目录，连同私密文件单独安全传输，再恢复并启动。重建镜像不会清空绑定目录。图片本体由 Lsky 单独备份。

Docker Desktop 下 Lsky 需在宿主机 16 端口提供 /api/v1/upload，返回路径通过 https://lsky.remnants.cc:2096 访问。Linux 需要将 host.docker.internal 映射至 host-gateway。将令牌保存到上述私密文件后运行 docker compose up -d --force-recreate。单图最多 20 MB，图床与代理还可能有更低限制。删除草稿不会删除公开图片。
