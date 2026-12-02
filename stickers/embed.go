package stickers

import "embed"

// BuiltinMeta 描述内嵌初始表情包的元数据。
type BuiltinMeta struct {
	ID       string
	Name     string
	FileName string
	Tags     []string
}

// EmbeddedFS 打包内置星汐初始表情包贴纸。
//
//go:embed *.jpg
var EmbeddedFS embed.FS

// BuiltinManifest 列出内置 6 张星汐情绪表情包的初始清单。
var BuiltinManifest = []BuiltinMeta{
	{ID: "happy", Name: "开心贴贴", FileName: "happy.jpg", Tags: []string{"开心", "比心", "喜欢", "元气"}},
	{ID: "shy", Name: "害羞脸红", FileName: "shy.jpg", Tags: []string{"害羞", "脸红", "直球", "贴贴"}},
	{ID: "sleepy", Name: "困困打哈欠", FileName: "sleepy.jpg", Tags: []string{"困倦", "晚安", "犯困", "抱枕"}},
	{ID: "curious", Name: "歪头推理", FileName: "curious.jpg", Tags: []string{"好奇", "思考", "推理", "疑惑"}},
	{ID: "pout", Name: "鼓脸小傲娇", FileName: "pout.jpg", Tags: []string{"傲娇", "哼", "吐槽", "委屈"}},
	{ID: "cheers", Name: "投喂干杯", FileName: "cheers.jpg", Tags: []string{"投喂", "干杯", "吃面", "庆祝"}},
}
