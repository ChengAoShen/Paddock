package nui

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// StringOf is a text property's value as a function: what a shared control
// takes as a string, a function, a signal or a memo.
func StringOf[V ui.StringValue](v V) func() string {
	switch v := any(v).(type) {
	case string:
		return func() string { return v }
	case func() string:
		return v
	case interface{ Get() string }:
		return v.Get
	}
	s := fmt.Sprint(v) // a type of its own made of a string
	return func() string { return s }
}

// BoolOf is StringOf for a bool property's value.
func BoolOf[V ui.BoolValue](v V) func() bool {
	switch v := any(v).(type) {
	case bool:
		return func() bool { return v }
	case func() bool:
		return v
	case interface{ Get() bool }:
		return v.Get
	}
	on := fmt.Sprint(v) == "true"
	return func() bool { return on }
}

// ListOf is StringOf for a list.
func ListOf[T any, V ui.ListValue[T]](v V) func() []T {
	switch v := any(v).(type) {
	case []T:
		return func() []T { return v }
	case func() []T:
		return v
	case interface{ Get() []T }:
		return v.Get
	}
	panic(fmt.Sprintf("nui: %T is no list", v))
}

// flip turns a signal over: what a button that opens and closes does.
func flip(b *ui.Signal[bool]) { b.Set(!b.Peek()) }
