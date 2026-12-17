# Sub2API Lite

个人电脑上的 OpenAI / GPT 网关。打开 [主页](http://127.0.0.1:8081/) 就能查看请求、用量、响应时间和模型分布。无需创建网站账号或登录。

只接入 OpenAI，支持 OAuth、Codex 会话导入和 API Key。所有账号共用一个 OpenAI 分组、一把本机 API 密钥和一套代理设置。Lite 不提供用户管理、充值支付、订阅、兑换码、推广返利、渠道定价或渠道监控。每个人在自己的电脑上独立部署。

## 安装

先安装 Git、Python 3.9 或更高版本，以及带 Compose v2 的 Docker。在项目根目录运行以下命令。

~~~sh
git clone https://github.com/WildMeowGames/sub2api-lite.git
cd sub2api-lite
python lite.py
~~~

部分系统需要将命令中的 python 换成 python3。首次启动会下载依赖、从源码构建镜像，并创建专用 PostgreSQL、Redis 和数据卷。浏览器打开 http://127.0.0.1:8081/ 即可。

1. 如需代理，先在「系统设置」填写 HTTP 代理主机和端口。设置长期有效，留空并保存即可恢复直连。
2. 在「账号管理」添加或导入 OpenAI 账号。卡片显示状态、并发和已用额度，右上角可以暂停或恢复调度。勾选多个账号即可批量操作。
3. 在主页「API 接入」复制接口地址和密钥，填入客户端。默认地址为 http://127.0.0.1:8081/v1。首次启动自动创建密钥，重置后旧密钥立即失效，历史用量保留。

## 更新与管理

~~~sh
git pull --ff-only
python lite.py
~~~

用 python lite.py status 查看运行状态，python lite.py stop 停止服务。再次运行 python lite.py 会保留现有数据。首次启动前可通过 LITE_PORT 环境变量选择其他本机端口。

## 数据与安全

- 使用仓库根目录的 compose.yaml。旧版 deploy 目录里的示例和镜像针对原版部署，不能用于启动 Lite。
- 默认只监听宿主机 127.0.0.1。免登录意味着本机其他进程也可管理密钥和上游账号。请使用受信任的个人电脑，避免公开端口、隧道转发、共享主机或反向代理。
- Python 启动脚本生成 .env.lite.local，其中包含数据库、缓存和应用密钥。请妥善保管并与数据卷一起备份。不要将密钥、账号导出文件或数据卷分享给其他人。
- 请使用独立的新数据库。Lite 在数据库中保留一条不可登录的内部归属记录，用来关联密钥和用量。个人模式不要求预充值，上游服务仍可能按使用量收费。

## 维护方式

本仓库由 WildMeowGames 个人维护，仅仓库所有者可以推送分支和标签。仓库公开，方便大家克隆和拉取更新。暂不接收 Pull Request。遇到使用问题可以提交 Issue，请先移除密钥、账号信息及其他敏感内容。

## 项目来源

本项目基于 [Wei-Shaw/sub2api](https://github.com/Wei-Shaw/sub2api) v0.2.30 独立维护，保留原项目的版权声明及 [LGPL v3.0 或更高版本许可](LICENSE)。本分支的启动方式和功能以此页为准。
