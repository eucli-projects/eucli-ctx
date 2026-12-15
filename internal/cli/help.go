package cli

import (
	"fmt"

	euclictx "eucli-ctx"
)

func mainHelpText() string {
	return fmt.Sprintf(`ectx %s - 极简统一预设上下文聚合 CLI（eucli-ctx）

用法:
  ectx [全局选项] <命令> [子命令] [参数...]

命令:
  get       按预设名展开嵌套占位符、执行外部命令并聚合输出
  portal    查看或编辑自定义顶层导读目录（show / set / clear）
  preset    管理平级预设与依赖图（list / show / set / patch / remove / deps / tree / callers / validate）
  search    跨文本预设与程序预设执行全文与命令检索
  index     查看、校验或重建派生 JSON 索引（show / verify / rebuild）
  config    管理全局便携配置（show / set / reset）
  guide     阅读内嵌多主题体系指南（无参数列目录 / <主题名> / all）
  version   输出当前版本号
  help      查看命令操作手册

全局选项:
  --data-dir <DIR>  覆盖便携数据目录（默认 <exe目录>/ectx-data，也可用 ECTX_DATA_DIR）
  --json            以结构化 JSON 输出结果与错误
  -v, --version     输出版本号
  -h, --help        显示帮助信息

退出码:
  0  成功
  1  内部错误（INTERNAL_ERROR）
  2  参数、校验或占位符语法错误（INVALID_ARGUMENT / VALIDATION_FAILED / PLACEHOLDER_SYNTAX_ERROR）
  3  配置、数据目录或存储损坏错误（DATA_DIR_INVALID / CONFIG_INVALID / STORE_CORRUPT）
  4  外部命令执行失败、超时或输出超限（COMMAND_FAILED / COMMAND_TIMEOUT / OUTPUT_TOO_LARGE）
  5  目标不存在或引用断裂（PRESET_NOT_FOUND / DANGLING_REFERENCE / GUIDE_NOT_FOUND）
  6  版本冲突、循环引用或预设仍被引用（VERSION_CONFLICT / CYCLE_DETECTED / PRESET_IN_USE）

查看详情:
  ectx help <命令>    例如  ectx help preset
  ectx portal         先看当前维护的顶层预设导读目录
  ectx guide          查看内嵌多主题体系指南
`, euclictx.Version())
}

func helpFor(topic string) (string, bool) {
	switch topic {
	case "":
		return mainHelpText(), true
	case "get":
		return `ectx get - 展开预设并聚合上下文输出

用法:
  ectx get <预设ID> [--dry-run] [--max-chars N] [--max-depth N] [--json]

说明:
  运行前先执行全链路预检（查环、查断链、查语法），一旦存在循环或缺失目标
  立即快速报错且不执行任何外部命令。程序型预设的标准输出按纯文本原样回填，
  绝不做二次占位符解析。

选项:
  --dry-run        仅完成全链路预检并展示执行计划与依赖树，不运行任何外部命令
  --max-chars <N>  限制最终聚合输出的最大字符数（0 表示不限）
  --max-depth <N>  限制本次展开的最大嵌套深度（0 表示不限）
`, true
	case "portal":
		return `ectx portal - 管理自定义顶层导读目录

用法:
  ectx portal [show] [--raw] [--json]
  ectx portal set (--content <TEXT> | --content-file <PATH|-> | --spec-file <PATH|->) [--expected-version N] [--dry-run] [--json]
  ectx portal clear [--expected-version N] [--dry-run] [--json]

说明:
  所有预设存储上完全平级；顶层导读用于手动收敛常用顶层入口、预设 ID 与说明，
  方便人或 AI 第一眼定位，而不被全量列表刷屏。
`, true
	case "preset":
		return `ectx preset - 管理平级预设、双向引用关系与预检校验

用法:
  ectx preset list [--kind text|command] [--tag <TAG>] [--json]
  ectx preset show <ID> [--raw] [--json]
  ectx preset set <ID> (--spec-file <PATH|-> | --kind text|command ...) [--expected-version N] [--dry-run] [--json]
  ectx preset patch <ID> [增量参数...] [--expected-version N] [--dry-run] [--json]
  ectx preset remove <ID> [--expected-version N] [--force] [--dry-run] [--json]
  ectx preset deps <ID> [--depth N] [--tree] [--json]
  ectx preset tree <ID> [--depth N] [--json]
  ectx preset callers <ID> [--depth N] [--tree] [--json]   (别名: rdeps / used-by)
  ectx preset validate [<ID> | --all] [--json]

set 参数（整包写入，与 --spec-file 互斥）:
  --kind <text|command>      预设形态：本地文本型（text）或外部程序型（command）
  --desc <TEXT>              预设简介
  --tag <TAG>                标签（可重复）
  --content <TEXT>           text 预设正文内容
  --content-file <PATH|->    从文档或标准输入 '-' 读取 text 预设正文
  --command <CMD>            command 预设外部可执行程序或解释器
  --arg <ARG>                command 附加参数（可重复）
  --env <KEY=VALUE>          command 附加环境变量（可重复；展示时敏感项自动脱敏）
  --work-dir <DIR>           command 工作目录
  --timeout-ms <N>           command 单步超时毫秒数（0 使用全局默认）
  --trim                     裁剪 command 标准输出末尾换行符（默认原样保留）

patch 增量参数:
  --spec-file <PATH|->       传入 JSON 补丁文件或标准输入 '-'
  --desc / --content / --content-file / --command / --arg / --clear-args
  --add-env / --remove-env / --add-tag / --remove-tag / --work-dir / --timeout-ms / --trim / --no-trim
`, true
	case "search":
		return `ectx search - 跨文本与外部命令预设执行检索

用法:
  ectx search <关键词> [--kind text|command] [--tag <TAG>] [--case-sensitive] [--limit N] [--json]

说明:
  同时检索预设 ID、简介、标签、文本型正文以及程序型命令与参数；
  敏感环境变量值永远不参与检索与展示。
`, true
	case "index":
		return `ectx index - 管理派生 JSON 索引（index.json）

用法:
  ectx index [show] [--json]
  ectx index verify [--json]
  ectx index rebuild [--json]
`, true
	case "config":
		return `ectx config - 管理全局便携配置

用法:
  ectx config [show] [--json]
  ectx config set [--default-timeout-ms N] [--max-output-bytes N] [--max-total-chars N] [--max-nesting-depth N] [--dry-run] [--json]
  ectx config reset [--dry-run] [--json]
`, true
	case "guide":
		return `ectx guide - 阅读内嵌多主题体系指南

用法:
  ectx guide [list | <主题名> | all] [--json]

可用主题:
  overview   体系概览与核心理念（唯一预设实体、平级存储与顶层导读）
  presets    本地文本型与外部程序型预设写入规范
  nesting    占位符语法、无限嵌套、双关口防回环与双向引用树
  usage      日常检索、索引维护、退出码与自动化钩子用法
  all        一次输出全部主题全文
`, true
	default:
		return "", false
	}
}
