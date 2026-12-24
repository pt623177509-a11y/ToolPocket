package store

import (
	"strings"
	"testing"
)

func TestFilterJSONBody(t *testing.T) {
	raw := `{"z":1,"a":[true,{"k":"v"}],"o":{"s":"中文","x":-2},"a/b":3,"t~":4}`
	// A field of an object, a nested field, an array item and escaped keys.
	out := FilterJSONBody(raw, []string{
		ChildKeyPointer("", "z"),
		ChildKeyPointer(ChildKeyPointer("", "o"), "x"),
		ChildIndexPointer(ChildKeyPointer("", "a"), 1),
		ChildKeyPointer("", "a/b"),
		ChildKeyPointer("", "t~"),
	})
	want := "{\n  \"a\": [\n    true\n  ],\n  \"o\": {\n    \"s\": \"中文\"\n  }\n}"
	if out != want {
		t.Fatalf("filtered =\n%s\nwant\n%s", out, want)
	}
	// Order and numbers survive untouched when nothing matches.
	if got := FilterJSONBody(`{"b":1.50,"a":-0}`, []string{"/missing"}); got != "{\n  \"b\": 1.50,\n  \"a\": -0\n}" {
		t.Fatalf("order or numbers changed:\n%s", got)
	}
	// No disabled paths, or broken JSON, leaves the body alone.
	if got := FilterJSONBody(raw, nil); got != raw {
		t.Fatalf("empty list changed the body")
	}
	if got := FilterJSONBody("{not json", []string{"/a"}); got != "{not json" {
		t.Fatalf("broken JSON changed: %q", got)
	}
	// An emptied object stays valid JSON.
	if got := FilterJSONBody(`{"only":1}`, []string{"/only"}); got != "{}" {
		t.Fatalf("emptied object = %q", got)
	}
}

func TestChildPointerEscaping(t *testing.T) {
	p := ChildKeyPointer("", "a/b~c")
	if p != "/a~1b~0c" {
		t.Fatalf("pointer = %q", p)
	}
	if !strings.HasPrefix(p, "/") {
		t.Fatal("pointer must start with /")
	}
}
