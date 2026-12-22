# OwO! Host 工程约定

按个人项目 A 档执行。面板可在局域网执行电源操作：登录、确认和跨站防护须有测试，发布前跑 govulncheck 与 npm audit，电源操作先在测试虚拟机验收。权威范围、需求编号与设计见 docs/DESIGN.md，排期见 docs/PLAN.md。对外发布前重新评定门禁。设计文档统一位于 docs/。
Go 使用 gofmt、标准库 HTTP 与显式错误；React 使用 TypeScript strict、语义化控件与 CSS tokens。领域层零第三方依赖，平台协议只在适配器内处理。接口版本化；凭据由环境注入，日志不输出凭据。
新增模块通过入口注册；概览、设备和虚拟机共用导航、主题和页面外框。提交前运行 Go 测试、vet、前端类型检查和浏览器冒烟；依赖由 npm 锁文件固定。

## 开发注意事项

- 设计、文档、界面说明和错误提示都用简短自然的语言。说清用户要看什么、做什么；同一件事说一次。
- 代码优先写清正常流程。保持简洁、安全、易复用、易维护；命名写明用途，抽象应解决已有的重复。
- 在输入、网络和系统调用边界处理实际错误。避免层层重复校验、为假设场景预留分支或吞掉排障信息。
- 评审时同时检查文字和实现。删去多余解释、重复逻辑、无调用方的通用层。

## 设计规范与文档同步

新对话、恢复的对话，以及长对话压缩之后都适用。

动手之前先加载 skill：

- 任何开发工作：`software-engineering`，以及本仓库的 `owo-host-dev`。
- 涉及界面时再加 `ui-ux-design` 和 `owo-frontend-ui-release`。后者源自 OwO! TravelAI，它的品牌色、分支前缀和仓库路径不适用于这里，界面规则以 docs/DESIGN.md 为准。
- 发布版本时用 `owo-host-release`，步骤由 `scripts/release.py` 执行，推送前先让用户确认。
- 已经看不到 skill 正文时重新加载；加载不到就告诉用户。加载 skill 不代表获准提交、推送或部署。

每次改动都在同一次工作中更新文档：

| 改了什么 | 更新哪些文档 |
|---|---|
| 页面、命令、参数、安装步骤 | README.md 对应系统的章节、docs/PACKAGE-*.md、internal/manual/manual.go |
| 接口、需求、界面规则 | docs/DESIGN.md |
| 用户能感知的变化 | docs/CHANGELOG.md 的“未发布” |
| 里程碑、真机验收 | docs/PLAN.md、docs/WORKSTATION-VALIDATION.md |
| 测试、打包、开发流程 | README.md 的“开发与验证”、.claude/skills/owo-host-dev |

完整对照见 .claude/skills/owo-host-dev/references/doc-map.md。完成时说明更新了哪些文档；没有需要更新的，说明原因。
