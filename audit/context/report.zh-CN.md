# 仓库文本审计与盲法消融

2026-12-05，以工作树为实验输入，包含此前未提交的代码。原始 20 份 Markdown 共 222,493 字节，处理后同一文件集合共 50,653 字节。仓库内的 AGENTS.md、项目技能和 Cursor 规则均为 0 份。审计数据和实验产物单独计数，未加入智能体启动上下文。

## 文件与逐条分类

| 原始路径 | 原字节 | 现字节 | 主实验中实际读过的次数（按会话） |
| --- | ---: | ---: | ---: |
| `README.md` | 2,903 | 2,903 | 1 |
| `README.zh-CN.md` | 2,650 | 2,650 | 0 |
| `docs/admin-pages.md` | 28,025 | 2,292 | 6 |
| `docs/admin-resource-review.md` | 9,766 | 0 | 3 |
| `docs/ai.md` | 3,994 | 3,994 | 2 |
| `docs/core-review.zh-CN.md` | 6,877 | 6,877 | 1 |
| `docs/development.md` | 4,059 | 2,063 | 3 |
| `docs/frontend.md` | 5,616 | 5,616 | 3 |
| `docs/http.md` | 2,912 | 2,912 | 3 |
| `docs/installation.md` | 2,075 | 2,075 | 0 |
| `docs/modules.md` | 5,042 | 5,042 | 3 |
| `docs/plans/menu-permission-i18n.md` | 19,399 | 0 | 0 |
| `docs/plugins.md` | 3,136 | 3,136 | 3 |
| `docs/storage.md` | 3,938 | 3,938 | 0 |
| `docs/verification.md` | 3,934 | 556 | 3 |
| `plan/README.md` | 46,397 | 691 | 0 |
| `plan/custom-models.md` | 26,074 | 538 | 3 |
| `plan/file-library-upload.md` | 4,403 | 4,403 | 1 |
| `plan/report-relations.md` | 7,596 | 424 | 0 |
| `plan/universal-report.md` | 33,697 | 543 | 1 |

逐条账本共 1433 条范围记录，D 重复实现 554，E 可强制执行 557，J 判断、历史或待决设计 322。同一行含不同主张时可有多条记录。每条记录带原始行号、证据及处置意见。历史测量标识为历史记录，产品提案保留其提案身份。各源文件决定见 `inventory.json`。

[claims-arch](claims-arch.tsv) [claims-data](claims-data.tsv) [claims-ops](claims-ops.tsv) [claims-public](claims-public.tsv) [claims-report](claims-report.tsv) [claims-ui](claims-ui.tsv)

## 同一个插件任务的评分

在 sample 插件上下文中生成 notes 行编辑操作和配套 Lumi 页面，覆盖跨层记录 ID、两个字段的数据绑定、多行正文、翻译和保存。该任务是实际开发中会交付的 JSON 产物，实验没有向产品中添加 notes 业务接口。A 提供原先全部 20 份文档，B 只提供原版后台页指南，C 只提供代码。D、E 是主实验完成后的两轮定向复测。D 的指南为 2,041 字节。E 为 2,292 字节，补充一段值绑定示例。所有文本均按需读取。

| 条件 | 三次总分（满分 10） | 中位数 |
| --- | --- | ---: |
| A | 10, 9, 10 | 10 |
| B | 10, 10, 10 | 10 |
| C | 6, 6, 7 | 6 |
| D | 8, 8, 8 | 8 |
| E | 10, 10, 10 | 10 |

按预登记阈值，E 较 D 恰好提高 2 分，原版 B 和全量 A 均未再提高中位数。最终保留 E 的 2,292 字节，只在后台页面任务中按需查阅。根目录没有新增智能体指令。

初次运行前冻结了任务、八项自动探测、两项模型评分以及“更大文本中位数至少增加 2 分”的阈值。D、E 各自在启动新会话前冻结文字和同一阈值。两轮后续优化使用了主实验中已经观察到的失败。它们测量这道题上的可复现性，跨任务效果尚待检验。

A 与 B 的中位数相同。A 的三次会话从 Markdown 返回的文本分别为 107,295、97,094 和 107,417 字节，含重复打开。一次产物向 Input 和 Textarea 写入 Catalog 不接受的 width 属性。原文中的强制全宽措辞与这个错误相符，单次失败无法归因到具体句子。无文档时三次都把记录路径写成 /$drawer/id，其中两次的输入没有值绑定。D 的三次产物都读对了记录路径，但依然遗漏字段写回。独立评判给 D 的往返项各 1 分，与自动探测结果相冲突。表中保留原始盲评分数。

## 运行记录与泄漏核查

生成使用 gpt-6.2-astra，推理设置为 max。每次使用全新线程和独立的单提交仓库。对各提交排除 Markdown 后的 Git 树计算摘要，结果一致。相同的任务提示仅替换随机的读取入口编号。两个主实验会话在提交前遇到上游 HTTP 429，以全新会话重跑。两个不可用的评判模型在接收文件前报错，实际盲评使用独立的 gpt-6.1-sol。评判只读取重新编号、按键排序的 JSON，不接触提交、分组、生产者回复、文件访问记录或探测分。

核对了本机可见的会话日志、工具调用、实际 shell 命令、退出码以及网关返回内容的范围和摘要。成功的生成会话只通过对应编号读取快照。目录枚举和文件正文读取分别记录。启动提示携带平台公用说明和技能目录，未发现仓库文档正文注入。未发现会话访问其他条件、评分规则或前面的用户对话。共享主机并非文件系统强隔离，结论限于可见的日志。

从未打开正文的文档为 `README.zh-CN.md`、`docs/installation.md`、`docs/plans/menu-permission-i18n.md`、`docs/storage.md`、`plan/README.md`、`plan/report-relations.md`。缺乏打开记录仅适用于这项任务。安装手册、运维备份说明和未执行的产品设计仍有独立的人类读者。

## 执行机制与验证

- 页面检查从真实 openDrawer 动作进入目标页面，沿 children 和 slots 找到可达字段。错误的抽屉 ID、未绑定的可编辑叶子字段，以及在明确指定的 modal 内使用多行字段，分别产生定位到调用方的诊断。已有 Catalog 负责组件属性及其合法性。用所有盲化产物重新跑过静态检查，结果见 lint-replay.json。
- 常规 go test 会检查核心源码对 starter 和官方业务模块的依赖方向。PR 检查发布清单和架构依赖。标签或手动触发的发布工作流另行检查公开依赖、tidy 差异和完整测试。
- 核心 race 测试、go vet、starter 和六个消费模块测试通过。发布检查在临时模块正反例均按预期响应。在真实仓库中，关闭本地替换后因 runa/ai/tool@v0.1.4 无法解析而失败。远端 CI 没有实际触发。
- 移除旧迁移执行计划、固定本机路径、过期的实施步骤和重复类型表。保留运维资料、实测记录和有独立读者的设计取舍。跨库 UI、浏览器交互、运维权限和未实施功能的检查缺口记录在逐条账本，未计作已自动化。

## 复核

`protocol.json`、`followup-protocol.json`、`binding-protocol.json` 保存阈值及候选哈希。原始协议 SHA-256 为 `82229e9be85ed8ad3ca95d2939924f353c0256b7d341a4fe99d7d059400fe563`。`scorecard.json` 含各组提交、匿名产物与分数，`objective.json`、`judge.json` 和 `traces/` 保存逐项探测、盲评理由和读取轨迹。本机输入 Git 包在 `.aula/context-audit/inputs.bundle`。

```sh
python3 audit/context/verify.py
python3 audit/context/probe.py audit/context/artifacts --catalog ../dux-js/packages/check/dist/cli.js
```
