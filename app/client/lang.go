package client

import (
	"reflect"
	"sync/atomic"
)

// Language is the pages' language ("zh" or "en"), set before a source is
// made. With "zh" the sample workspace's prose reads in Chinese (names of
// products, models, machines and commands stay as they are), and agentd is
// asked for split line names in it.
func Lang() string { return lang.Load().(string) }

// SetLanguage sets the language and whether the sample's role names are in
// English (the app sets both for pages in English); any goroutine may call
// it or read them.
func SetLanguage(l string, englishRoles bool) {
	lang.Store(l)
	rolesEn.Store(englishRoles)
}

var (
	lang    atomic.Value
	rolesEn atomic.Bool
)

func init() { lang.Store("en") }

// EnglishRolesOn reports whether the sample's role names are in English.
func EnglishRolesOn() bool { return rolesEn.Load() }

// AddZh adds Chinese for strings a source writes (the sample workspace's
// prose). Call it from an init function: the table is read without a
// lock.
func AddZh(m map[string]string) {
	for k, v := range m {
		zhText[k] = v
	}
}

// Zh gives s in the pages' language, when it is one the table knows.
func Zh(s string) string {
	if Lang() == "zh" {
		if v, ok := zhText[s]; ok {
			return v
		}
	}
	return s
}

// ZhAll puts every string held in v (a pointer) that zhText knows into
// Chinese. Only whole strings match, so IDs and paths are left alone.
func ZhAll(v any) {
	if Lang() != "zh" {
		return
	}
	zhValue(reflect.ValueOf(v))
}

func zhValue(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			zhValue(v.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Field(i); f.CanSet() {
				zhValue(f)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			zhValue(v.Index(i))
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			e := v.MapIndex(k)
			if e.Kind() == reflect.String {
				if t, ok := zhText[e.String()]; ok {
					v.SetMapIndex(k, reflect.ValueOf(t).Convert(e.Type()))
				}
				continue
			}
			// Map values are not addressable: walk a copy, put it back.
			c := reflect.New(e.Type()).Elem()
			c.Set(e)
			zhValue(c)
			v.SetMapIndex(k, c)
		}
	case reflect.String:
		if t, ok := zhText[v.String()]; ok && v.CanSet() {
			v.SetString(t)
		}
	}
}

var zhText = map[string]string{
	// Names and words the client writes into the workspace and
	// conversations (the sample adds its prose: client/sample/zh.go).
	"Lead":          "负责人",
	"Advisor":       "顾问",
	"Secretary Bot": "秘书 Bot",
	"Fallback":      "备用",
	")":             "）",
	"Its conversation is in its parent's, on its card.": "它的对话在父 Agent 的对话里，在它的卡片上。",

	// Checkpoints, splits (the fold's own words: convfold.ZhText)
	"Checkpoint %d · %s": "检查点 %d · %s", "split": "拆分", "rejoin": "汇合", "Changes": "改动",

	// Account switches (switches.go)
	"Switched account: %s → %s": "已切换账号：%s → %s",
	"used up":                   "已用完", "it failed": "它出了问题", "your account order": "按你的账号顺序", "kept for the prompt cache": "为提示缓存保留",
	"Light tier": "轻量档", "Standard tier": "标准档", "Heavy tier": "重度档", "Your own sign-in": "你自己的登录",
}
