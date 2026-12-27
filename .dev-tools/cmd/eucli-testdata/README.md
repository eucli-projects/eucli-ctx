> 归属：[开发工具总索引](../../README.md)

# `eucli-testdata`：测试数据即代码生成器

基于 `common/testdatagen` 引擎的 `eucli-ctx`（`ectx`）v2 统一预设确定性造数工具，支持 `list` / `generate` / `clean` 子命令、五类业务主题原子（`base-minimal` / `nested-tree` / `bulk-random` / `edge-cycle` / `corrupt-state`）与三档预设（`minimal` / `showcase` / `stress`）。

所有输出仅写入显式指定的仓外 `--out` 目录，强制拦截源码仓内、盘符根、系统目录及与 `ECTX_DATA_DIR` 重叠的路径；`--append` 增量追加不覆写既有批次预设文件，`--reset` 与 `clean` 仅操作携带合法 `.eucli-testdata.json` 标记清单的目录。
