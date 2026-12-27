> 归属：[开发工具总索引](../../README.md)

# `verify-testdata`：测试数据端到端验收原子

在隔离会话中黑盒驱动 `eucli-testdata` 与真实 `ectx` 二进制，校验同种子目录指纹确定性、增量追加保旧与索引一致、`showcase`/`stress`/`edge-cycle`/`corrupt-state` 全场景消费、受保护路径与 `ECTX_DATA_DIR` 负向守卫、安全清理以及工作区零污染。
