# New API 自定义任务插件

插件由管理员单独上传和激活。仓库更新不会自动安装插件。每个目录中的 `plugin.js` 是上传入口，`SHA256SUMS` 记录当前源码、测试和说明的校验值。

| 注册名 | 模型与使用说明 | 上传入口 |
|---|---|---|
| `alibaba` | [万相、HappyWan 与图片模型](alibaba/README.md) | [plugin.js](alibaba/plugin.js) |
| `doubao` | [Seedance 与 Seedream](doubao/README.md) | [plugin.js](doubao/plugin.js) |
| `kling` | [可灵视频](kling/README.md) | [plugin.js](kling/plugin.js) |
| `magi-2` | [MAGI-2 视频](magi-2/README.md) | [plugin.js](magi-2/plugin.js) |

自定义版本由 `zshenghai` 维护。Alibaba、Doubao 和 Kling 基于 QuantumNous 的 [New API 内置任务插件](../plugins/tasks/) 修改，原始实现与自定义版本分别维护。

## 升级与回退

1. 在项目根目录运行离线测试，核对插件注册名、版本及文件校验值。即使只修改作者，源码发生变化也要使用新版本号。
2. 私下保存当前插件版本和渠道配置。核对入口、模型映射、计量字段、在途任务和旧任务查询。仅模型 ID 不同时，优先使用各插件说明中的渠道配置。
3. 只上传对应的 `plugin.js`。首次上传可能立即生效，同名版本激活会影响全部绑定渠道。激活后用已有成功任务检查查询、制品预览和下载。视频另验拖动播放。
4. 发生回归时，先确认旧版本能处理在途任务，再通过版本历史切回已验证的版本。保留仍需查单的注册名和绑定。

```powershell
node --test ./extend-plugin/alibaba/plugin.test.mjs ./extend-plugin/doubao/plugin.test.mjs ./extend-plugin/kling/plugin.test.mjs ./extend-plugin/magi-2/plugin.test.mjs
```

## 提交范围

新增插件默认忽略。核对原厂公开文档、协议与许可，检查源码、注释、测试和说明，使用合成示例完成离线验证后，再按目录加入 [允许清单](.gitignore)。接口根地址、凭据、私有映射和商务配置留在渠道后台。真实任务、账单、历史包和回退副本留在本地。
