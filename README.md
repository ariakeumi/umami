# Umami Lite · Go + SQLite / PostgreSQL

面向个人网站的独立服务。一个 Go 进程提供中文仪表盘、原版浏览器埋点脚本、认证、采集和报表。可直接使用本地 SQLite 文件，也可连接已有的 Umami 3.5.1 PostgreSQL 数据库。代码复用仓库里的 Zen 样式、Logo、指标卡、格式化工具和 tracker。构建和运行均无需 Next.js。

浏览器、系统、设备和国旗图标随程序打包。仪表盘通过浏览器向 icons.duckduckgo.com 请求网站和来源的图标，请求包含相应域名。加载失败时显示本地地球图标。

## 使用 SQLite 新建站点

在仓库根目录执行。已有二进制时可跳过构建。SQLite 驱动内置，无需安装数据库服务或启用 CGO。

```sh
make build
mkdir -p -m 700 data
export DATABASE_URL="sqlite:./data/umami.db"
export APP_SECRET="$(openssl rand -hex 32)"
export SQLITE_ADMIN_PASSWORD="$(openssl rand -hex 16)"
printf '首次登录密码 %s\n' "$SQLITE_ADMIN_PASSWORD"
./umami-lite
```

首次启动自动建表并创建管理员。打开 http://127.0.0.1:3000/ ，用 `admin` 和上面生成的密码登录，在「设置 → 网站管理」添加站点。请安全保存密码和 `APP_SECRET`。重启时沿用同一文件路径和密钥，去掉 `SQLITE_ADMIN_PASSWORD`，重新设置此变量不会重置密码。程序不自动读取 .env。

支持相对路径 `sqlite:./data/umami.db`、绝对路径 `sqlite:///var/lib/umami/umami.db` 和 `file:./data/umami.db`。父目录须已存在且可写。建议单实例使用本地磁盘。容器需挂载整个数据目录并让 UID 65532 可写。采用 WAL 模式，在线备份可使用 SQLite 的 `.backup` 命令，直接复制时请先停服并保留同目录的 WAL 文件。

SQLite 文件仅供 Lite 使用。切换连接串不会迁移 PostgreSQL 的账号、站点或历史数据。

## 使用现有 PostgreSQL 数据库

先备份数据库，建议先在副本验证。需要已有的个人站点和有权访问它的账号。程序启动会检查部分必要字段，不建表、不执行 Prisma 迁移。不要对旧版本或空库直接启用。原来写入 ClickHouse 的历史事件不会从 PostgreSQL 自动恢复。

在仓库根目录运行以下命令。已有二进制时跳过构建。源码构建需要 Go 1.25+、Node.js 24、pnpm 11 和 make。构建在 web 内独立安装前端依赖。

```sh
make build
# 通过部署环境提前注入 DATABASE_URL 和 APP_SECRET
./umami-lite
```

打开 http://127.0.0.1:3000/ 。程序从环境读取配置，不自动读取 .env。登录使用原有用户名和 bcrypt 密码，登录态保存在内存中，365 天后或服务重启时失效。仅显示本人名下、未删除、无团队的站点。原始默认密码、已开启或被要求开启双重验证的账号无法登录，仍需使用原版处理。请勿为了使用 Lite 关闭双重验证。团队管理仍需使用原版。

## 后台设置

登录后点击侧栏「设置」。没有网站时也能进入。使用 PostgreSQL 时，以下操作与原版共用数据库。

- 网站管理支持新增、编辑、复制埋点代码和软删除本人名下的个人网站。删除后停止采集并保留历史记录。只读账号不能修改网站。复制代码时请使用访客可访问的公网地址打开后台。
- 账号设置可更改用户名和密码，保存后重新登录。新密码至少 10 个字符，最多 72 字节。
- 用户管理仅管理员可见，可新增账号、调整其他账号的角色。使用 PostgreSQL 时，修改角色会同时影响原版权限。
- 系统设置中的中英文、报表时区和主题保存在当前浏览器。管理员还可为自己的个人网站选择永久（默认）、90、180 或 365 天。策略写入 app_setting，服务启动后每小时检查一次，永久清除超期的事件、事件属性、会话属性、身份关联和不再使用的旧会话。启用前请备份共享数据库。清理失败时检查服务日志和数据库权限。

## 环境变量

| 变量 | 约定 |
|---|---|
| DATABASE_URL | SQLite 文件地址，或 pgx 兼容的 PostgreSQL 连接串，去掉 Prisma 专用参数。需要读取网站和认证表、读写采集表。 |
| SQLITE_ADMIN_PASSWORD | SQLite 新库首次启动必填，至少 10 个字符，最多 72 字节。 |
| APP_SECRET | 至少 32 个字符，尽量沿用原值以保持访客标识稳定。 |
| LISTEN_ADDR | 默认 127.0.0.1:3000，容器内默认 :3000。 |
| SECURE_COOKIE | 通过 HTTPS 反代部署时设为 1。 |
| TRUST_REAL_IP | 仅在后端只允许可信反代访问且反代始终覆盖 X-Real-IP 时设为 1。默认使用连接来源 IP。 |
| GEOIP_DB | 可选，GeoLite2 City 的本地 .mmdb 路径。缺省时不推断新访客地理位置，仍能查看历史数据。 |
| SALT_ROTATION | 与旧服务保持一致，默认按月。支持 day、week、month 或固定字符串。时区也应与旧服务一致，可用 TZ 指定。 |
| ALLOW_BOTS | 设为 1 可接收被识别为机器人的访问，默认丢弃。 |

反代应把整个域名根路径转到 Lite，启用 HTTPS。若反代不提供可信来源地址，多个使用相同浏览器的访客可能被合并。建议限制公网采集流量。切换前检查 /api/heartbeat、登录、历史统计和实际浏览器采集，避免两个采集端重复记录。使用原域名、/script.js、/api/send 和原站点 UUID 时可沿用现有基础埋点。共用 PostgreSQL 时切回原版只需切换反代，登录态和缓存令牌不通用。

## 范围

- 采集 event、identify、performance。记录页面、来源、UTM、点击标识、事件及访客属性，单次提交在一个事务内完成。属性支持嵌套、每次最多 50 项。按服务器接收时间记录。未移植历史导入、客户端盐、错误追踪、热力图或录像。
- 仪表盘提供多站点切换、全部时间（从当前站点首条有效记录当天至今）、自定义日期区间（按设置时区，含首尾两天）、最近 24 小时（默认）、今天及最近 7/30/90/365 天、上期对比、趋势图和分类排行，点击排行可筛选。在线人数取近 5 分钟，实时列表取近 30 分钟。事件和会话明细最多 100 条。如需通过 API 查询性能数据，需在脚本上启用 data-performance="true"。
- HTTP 入口为 POST /api/auth/login、POST /api/auth/logout、GET /api/websites 和 GET /api/websites/{id}/{metric}。metric 支持 stats、pageviews、metrics、active、daterange、realtime、sessions、events、performance。使用同源 Cookie。日期范围用毫秒时间戳 startAt 和 endAt，支持 timezone、unit、维度精确匹配，metrics 用 type 选择维度。Lite 使用独立的精简 API，不完整兼容旧版第三方 API 客户端。
- 沿用原版访客和访问 ID 的基础计算方式。UA 解析库、代理、盐和时区设置都会影响结果。自定义事件和性能样本不计入 PV，纯事件访问不计入概览 UV。排行按独立访客计数，自定义事件按次数计数。

## 构建容器和测试

推送到任意分支后，GitHub Actions 会发布 linux/amd64 和 linux/arm64 镜像到 `ghcr.io/ariakeumi/umami-lite:sha-<完整提交哈希>`。默认分支还会更新 `latest`。

在仓库根目录执行。容器最终阶段为 scratch，包含 Go 二进制和 CA 证书。PG 主机在容器中需要可达。SQLite 在大范围统计时可能需要临时文件。镜像已为 UID 65532 创建可写的 /tmp。若启用了只读根文件系统，请另外挂载可写的 /tmp 并预留排序空间，否则可能出现 `unable to open database file (14)` 或磁盘 I/O 错误。

```sh
docker build -t umami-lite .
docker run --rm -p 127.0.0.1:3000:3000 -e DATABASE_URL -e APP_SECRET umami-lite
```

```sh
make test
# 导出 LITE_TEST_DATABASE_URL 指向独立测试库后运行完整验证
go test -race -count=1 -v ./...
```

默认使用临时 SQLite 文件运行集成测试。配置 LITE_TEST_DATABASE_URL 后还会运行 PostgreSQL 用例。PostgreSQL 测试需要在测试库创建独立 schema 的权限，读取仓库迁移脚本并在测试结束后清理该 schema。不要用生产连接串运行测试。

## SQLite v1 或 v2 升级到 v3

新版可直接运行 v1 和 v2，启动时不会自动迁移。新建库使用 v3。事件、会话、会话属性、会话关联和概览的 created_at 使用 Unix 毫秒整数，session 和 visit 的 public_id 使用 16 字节 BLOB。网站、会话和访问的公开 UUID 保持不变。从 v1 升级时，事件主键改为整数，迁移同步转换事件属性引用，不保留原事件 UUID。直接查询数据库的外部脚本需调整。用户和属性记录自身的 UUID 保留。

正式切换前先备份并停止写入。Docker 用户可保留原有目录挂载，在宿主机仓库根目录运行以下命令，两个路径按实际情况替换。请使用磁盘目录并预留新库及临时文件空间。

```sh
python3 migrate_sqlite.py /home/umami/data/lite.db /home/umami/data/lite-v3.db
chown 65532:65532 /home/umami/data/lite-v3.db
```

工具只读打开源库，拒绝覆盖目标。如果旧库启用了概览加速，会重建加速表。核对输出后，用包含本次改动的镜像启动，设置 `DATABASE_URL=sqlite:/data/lite-v3.db`，保持原密钥。检查登录、历史报表和新埋点。保留旧库及其 WAL 文件。回退时停服并恢复原连接串和镜像，切换后的新增数据需另行同步。在线试迁移的副本不包含快照之后的写入，不可直接用于切换。
