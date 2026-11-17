<h1 align="center">Aula</h1>

<p align="center"><strong>基于 Runa、Oro 和 Lumi 的开箱即用后台系统</strong></p>

<p align="center"><a href="./README.md">English</a> · <strong>简体中文</strong></p>

> 状态：core、四个官方模块、CLI 和进程插件已实现并通过本地联调；公开依赖版本仍待发布，分发 starter 前须完成发布检查。

*Aula* 在拉丁语里指宫廷议事、理政的大殿，也就是处理事务的地方。Aula 把 DuxWeb 的几个框架整合成一个完整的后台产品，可以直接部署使用，也可以在上面开发自己的业务模块。

## 产品家族

| 项目 | 定位 |
| --- | --- |
| **Runa** | Go Web 框架 |
| **Oro** | Go ORM |
| **Lumi** | JSON 驱动的后台前端框架（`@duxweb/lumi`） |
| **Aula** | 整合以上三者的后台系统 |

Runa、Oro、Lumi 是给开发者引用的库；Aula 是产品，提供每个后台都要用的通用功能，并留出业务模块的扩展空间。

## 当前 core

- 将 Aula 模块接入 Runa 生命周期并按依赖排序。
- 提供类型化请求事件、以权限名命名的管理路由、递归菜单、模块资源和 OpenAPI 3.1 输出。
- 菜单 alias 与已注册路由名一致时，按该路由权限过滤菜单。
- 输出默认内嵌或项目自编译的 Lumi 后台基座、配置、manifest、模块页面与翻译。
- 提供数据库安装、表结构预览与同步、seed 和升级函数。

starter 已预装 `system`、`install`、`ai`、`knowledge`，提供自动安装重启、系统管理、AI 模型与助手、审批、MCP 令牌、文档入库和知识检索。已签名进程插件支持后台安装、升级、启停、卸载与恢复。

前端基座支持项目自己的构建目录、嵌入文件系统或 CDN。构建约定与 starter 配置见[前端基座和路径说明](./docs/frontend.md)。

## 开发依赖

发布配置使用带版本的模块依赖。跨仓库联调用临时 modfile 的 `replace`，发布配置不依赖兄弟仓库或开发机目录。[开发与发布说明](./docs/development.md)提供本地联调工具和发布前提。必须先通过公开依赖下载检查，才能保证外部开发者干净克隆后直接运行。

## 开发说明

- [模块、权限与命令](./docs/modules.md)
- [签名插件与市场](./docs/plugins.md)
- [AI、知识库与 MCP](./docs/ai.md)
- [系统存储与上传方式](./docs/storage.md)
- [默认首页与 HTTP 响应](./docs/http.md)
- [安装时自动创建数据库](./docs/installation.md)
- [本地验证与发布边界](./docs/verification.md)
- [架构方案](./plan/README.md)

## 许可证

MIT
