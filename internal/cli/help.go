package cli

import (
	"fmt"

	euclictx "eucli-ctx"
	"eucli-ctx/internal/exitcode"
)

func (e *runtimeEnv) runHelp(args []string) int {
	if len(args) == 0 {
		e.out(rootHelp())
		return exitcode.OK
	}
	return e.showCommandHelp(args[0], args[1:])
}

func (e *runtimeEnv) showCommandHelp(cmd string, _ []string) int {
	switch cmd {
	case "help":
		e.out(rootHelp())
	case "get":
		e.out(getHelp())
	case "preset":
		e.out(presetHelp())
	case "upstream":
		e.out(upstreamHelp())
	case "config":
		e.out(configHelp())
	case "guide":
		e.out(guideHelp())
	case "version":
		e.out(versionHelp())
	default:
		return e.fail(exitcode.InvalidArg(fmt.Sprintf("未知命令 %q（运行 `ectx --help` 查看可用命令）", cmd)))
	}
	return exitcode.OK
}

func rootHelp() string {
	return fmt.Sprintf(`ectx %s - 面向 AI 与自动化流程的上下文预设聚合与拉取 CLI（eucli-ctx）

用法:
  ectx [全局选项] <命令> [子命令] [参数...]

命令:
  get       按具名预设拉取并聚合上游上下文
  preset    管理上下文预设（list / show / set / patch / remove / validate）
  upstream  管理 ECP v1 上游服务与本地适配器（list / show / set / patch / remove / probe）
  config    管理全局便携配置（show / set / reset）
  guide     阅读内嵌多主题体系指南与 ECP v1 协议契约（无参数列目录 / <主题名> / all）
  version   输出当前版本号
  help      查看命令操作手册

全局选项:
  --data-dir <DIR>  覆盖便携数据目录（默认 <exe目录>/ectx-data，也可用 ECTX_DATA_DIR）
  --json            以结构化 JSON 输出结果与错误
  -v, --version     输出版本号
  -h, --help        显示帮助信息

退出码:
  0  成功
  1  通用/内部错误（INTERNAL_ERROR）
  2  参数或校验错误（INVALID_ARGUMENT / VALIDATION_FAILED）
  3  配置或数据目录错误（DATA_DIR_INVALID / CONFIG_INVALID）
  4  上游连通/超时/协议/业务失败（UPSTREAM_*）
  5  目标资源不存在（NOT_FOUND / UPSTREAM_NOT_FOUND / PRESET_NOT_FOUND）
  6  版本冲突或引用受阻（VERSION_CONFLICT / PRESET_IN_USE）

查看详情:
  ectx help <命令>    例如  ectx help get
  ectx guide          查看体系理念、ECP v1 协议与预设编排指南
`, euclictx.Version())
}

func getHelp() string {
	return `ectx get - 按具名预设拉取并聚合上游上下文

用法:
  ectx get <预设名> [选项]

选项:
  --var <KEY=VALUE>          传入运行时变量（可重复）
  --vars-file <PATH|->       从 JSON 对象文件或 stdin(-) 读取变量映射
  --max-chars <N>            覆盖本次输出的字符预算上限（0 表示不限，可覆盖全局默认上限）
  --fetch-timeout-ms <N>     覆盖本次单步上游拉取超时（毫秒）
  --dry-run                  仅展开预设、校验变量并输出执行计划，不请求上游
  --raw                      仅输出纯净内容正文（省去片段元信息边框）
  --json                     输出结构化 JSON

示例:
  ectx get dev-init
  ectx get repo-guide --var repo=eucli-ctx --max-chars 12000
  ectx get dev-init --dry-run --json
`
}

func presetHelp() string {
	return `ectx preset - 管理上下文预设

用法:
  ectx preset list [--tag <TAG>] [--json]
  ectx preset show <名称> [--resolved] [--var K=V ...] [--vars-file <PATH|->] [--json]
  ectx preset set <名称> (--file <PATH|-> | 快捷参数...) [--expected-version N] [--dry-run] [--json]
  ectx preset patch <名称> [增量参数...] [--expected-version N] [--dry-run] [--json]
  ectx preset remove <名称> [--expected-version N] [--force] [--dry-run] [--json]
  ectx preset validate [<名称> | --all] [--json]

set 快捷参数（整包写入，与 --file 互斥）:
  --upstream <ID>            指定单个来源的上游标识
  --params <JSON>            单来源参数 JSON 对象
  --params-file <PATH|->     从文件或 stdin(-) 读取单来源参数 JSON 对象
  --source-id <ID>           单来源标识
  --title <TEXT>             单来源默认标题
  --optional                 将单来源标记为可选降级
  --timeout-ms <N>           单来源超时覆盖（毫秒）
  --include <预设名>          引用子预设（可重复）
  --desc <TEXT>              预设简介
  --tag <TAG>                预设标签（可重复）

patch 增量参数（仅改动指定部分，保留其余字段）:
  --desc <TEXT>              更新预设简介
  --add-tag <TAG>            追加标签（可重复）
  --remove-tag <TAG>         移除标签（可重复）
  --add-include <预设名>     追加引用子预设（可重复）
  --remove-include <预设名>  移除引用子预设（可重复）
  --add-source-file <PATH|-> 从 JSON 文件或 stdin(-) 追加/更新一条 source
  --remove-source <ID>       按来源 ID 移除一条 source

示例:
  ectx preset set core-docs --file preset.json
  ectx preset patch core-docs --add-tag v2 --desc "更新说明"
  ectx preset validate --all
`
}

func upstreamHelp() string {
	return `ectx upstream - 管理 ECP v1 上游提供方

用法:
  ectx upstream list [--json]
  ectx upstream show <ID> [--json]
  ectx upstream set <ID> (--spec-file <PATH|-> | --kind http|exec ...) [--expected-version N] [--dry-run] [--json]
  ectx upstream patch <ID> [增量参数...] [--expected-version N] [--dry-run] [--json]
  ectx upstream remove <ID> [--expected-version N] [--force] [--dry-run] [--json]
  ectx upstream probe [<ID> | --all] [--json]

set 参数（整包写入，与 --spec-file 互斥）:
  --kind <http|exec>         传输协议类型
  --desc <TEXT>              上游简介
  --endpoint <URL>           http 上游基准地址（如 http://127.0.0.1:18420）
  --header <KEY=VALUE>       http 请求头（可重复；展示时敏感项自动脱敏）
  --command <CMD>            exec 上游可执行程序
  --arg <ARG>                exec 附加参数（可重复）
  --env <KEY=VALUE>          exec 附加环境变量（可重复；展示时敏感项自动脱敏）
  --work-dir <DIR>           exec 显式工作目录
  --connect-timeout-ms <N>   覆盖建连超时（毫秒）
  --probe-timeout-ms <N>     覆盖探活超时（毫秒）
  --fetch-timeout-ms <N>     覆盖拉取超时（毫秒）

patch 增量参数（仅改动指定部分，保留现有请求头/环境变量与超时）:
  --desc <TEXT>              更新简介
  --endpoint <URL>           更新 http 地址
  --add-header <K=V>         新增或覆盖单个请求头
  --remove-header <K>        删除单个请求头
  --add-env <K=V>            新增或覆盖单个环境变量
  --remove-env <K>           删除单个环境变量
  --connect-timeout-ms <N>   更新建连超时（0 恢复全局默认）
  --probe-timeout-ms <N>     更新探活超时（0 恢复全局默认）
  --fetch-timeout-ms <N>     更新拉取超时（0 恢复全局默认）

--spec-file JSON 示例:
  {"kind":"http","description":"知识库","endpoint":"http://127.0.0.1:18420","headers":{"Authorization":"Bearer xxx"}}
`
}

func configHelp() string {
	return `ectx config - 管理便携全局配置

用法:
  ectx config show [--json]
  ectx config set [选项] [--expected-version N] [--dry-run] [--json]
  ectx config reset --yes [--expected-version N] [--dry-run] [--json]

set 选项:
  --connect-timeout-ms <N>   HTTP 建连与 TLS 握手超时（毫秒，默认 3000）
  --probe-timeout-ms <N>     probe 探活超时（毫秒，默认 5000）
  --fetch-timeout-ms <N>     单步 fetch 默认超时（毫秒，默认 30000）
  --max-response-bytes <N>   单次上游响应最大字节数（默认 10485760）
  --default-max-chars <N>    默认输出字符上限（0 表示不限）

示例:
  ectx config show
  ectx config set --fetch-timeout-ms 15000 --expected-version 0
  ectx config reset --dry-run
`
}

func guideHelp() string {
	return `ectx guide - 阅读内嵌多主题体系指南

用法:
  ectx guide [list | <主题名> | all] [--json]

可用主题:
  overview   体系概览与职责边界
  protocol   ECP v1 上游接入协议
  presets    预设编排与安全写入
  usage      日常使用与钩子接入
  all        一次输出全部主题全文
`
}

func versionHelp() string {
	return `ectx version - 输出版本号

用法:
  ectx version [--json]
  ectx --version
`
}
