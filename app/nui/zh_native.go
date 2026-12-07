package nui

// zhNative are the Chinese of strings only the native views have (the
// web pages' strings come from zh_gen.go). Prefer adding a string to the
// pages' tables (frontend/src/zh.ts) when the pages use it too.
var zhNative = map[string]string{
	"Not native yet":                    "尚未原生化",
	"Not supported by this data source": "当前数据源不支持",
}
