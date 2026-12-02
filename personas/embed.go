package personas

import "embed"

// EmbeddedFS 打包内置默认人格卡 Markdown 文件。
//
//go:embed *.md
var EmbeddedFS embed.FS
