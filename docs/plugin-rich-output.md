# 插件富内容输出

这组通用 WASM 响应由宿主展示，不包含公众号或小红书业务。完整类型见 `internal/plugin/preview.go`。

## 响应协议

```json
{
  "preview": {
    "title": "文章预览",
    "html": "<section><h1>标题</h1><p>正文</p></section>",
    "text": "标题\n正文",
    "filename": "article.html",
    "fields": [
      {"id": "theme", "title": "主题", "type": "select", "options": [{"value": "clean", "label": "简洁"}]},
      {"id": "css", "title": "自定义 CSS", "type": "textarea"}
    ],
    "values": {"theme": "clean", "css": ""},
    "refreshCommand": "preview",
    "actions": [{"title": "生成文件", "command": "export"}]
  },
  "clipboard": {"html": "<p>正文</p>", "text": "正文"},
  "files": [{"name": "example.txt", "mediaType": "text/plain; charset=utf-8", "data": "aGVsbG8="}]
}
```

这些输出可以独立返回。Go 的 `File.Data` 是 `[]byte`，JSON 自动编码为 base64。

- `preview`、`files` 需要 `ui:panel`，`clipboard` 需要 `clipboard:write`。
- 控件支持 `string`、`textarea`、`bool`、`select`，最多 64 个。动作最多 32 个。
- 刷新和动作只能调用 manifest 声明的命令。动作收到表单值与自身 `args` 合并后的 `Request.Args`。
- 预览固定打开时的文档和空间服务。切换文章或空间后，动作仍针对原预览内容。
- 停用、卸载、重启、重新初始化后，旧实例迟到的响应不能重新打开界面。实例身份使用宿主生成的 epoch，不要求 `Instance` 实现可比较。

## 显示与保存

参数、按钮和文件保存均使用原生控件；HTML 仅用于展示。宿主净化标签、属性和静态样式，添加 CSP，并拦截 WebView 的导航和弹窗。图片需要内嵌成 data URL；预览 WebView 不自行下载远程资源。插件可以经已授权的宿主网络接口取得图片后内嵌。

正常的 HTTP/HTTPS/mailto/页内链接在导出内容中保留，预览窗口仍拦截导航。导出 HTML 和复制富文本使用同一套净化规则，包含 UTF-8 声明。无可用 WebView 时展示降级提示。

文件由用户选择保存位置，插件只能提供安全的文件名，不能指定任意文件路径。保存使用后台原子写入。复制和生成文件命令仍由用户主动触发。

## 容量

- 单个预览（HTML + text）、剪贴板输出（HTML + text）或文件最多 16 MiB。
- 包括控件、动作参数和状态等元数据在内，总输出最多 32 MiB。
- 有 `ui:panel` 权限时 stdout 上限为 48 MiB，以容纳 base64；其他插件保持原来的 1 MiB 上限。
- stderr 仍使用原有限制。

## 验证

```sh
CGO_ENABLED=0 go test ./internal/plugin
CGO_ENABLED=0 go test ./internal/app -run 'Cloud|Plugin|Preview'
ARCMD_SNAPSHOT=/absolute/output/path CGO_ENABLED=0 go test ./internal/app -run '^TestPluginPreviewSnapshot$'
```

覆盖权限、容量、危险文件名、HTML 净化、控件交互、空间和文档快照、剪贴板、导出，以及不可比较实例和迟到响应。
