package lyrics

import (
	"reflect"
	"strings"
	"testing"
)

func TestStripWordTags(t *testing.T) {
	got := StripWordTags("[00:01.00]<00:01.00>Hello <00:01.50>there  \n[00:02.00]plain")
	if got != "[00:01.00]Hello there\n[00:02.00]plain" {
		t.Fatalf("%q", got)
	}
	if s := "no tags here"; StripWordTags(s) != s {
		t.Fatal("changed")
	}
}

func TestSYLTFrames(t *testing.T) {
	got := SYLTFrames("[ar:Someone]\n[00:05.5]a\n[00:05.05]b\n[00:01.000]c\n[00:02.00][00:30.00]chorus\nuntimed")
	want := []Frame{{1000, "c"}, {2000, "chorus"}, {5050, "b"}, {5500, "a"}, {30000, "chorus"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}

func TestTrimToDuration(t *testing.T) {
	got := TrimToDuration("[ar:x]\n[00:01.00]a\n[00:20.00]b\n[00:05.00][00:40.00]c", 10000)
	if got != "[ar:x]\n[00:01.00]a\n[00:05.00][00:40.00]c" {
		t.Fatalf("%q", got)
	}
	if TrimToDuration("[01:00.00]a", 0) != "[01:00.00]a" {
		t.Fatal("zero duration must not trim")
	}
}

func TestLinesToLRC(t *testing.T) {
	p, s := LinesToLRC([]Line{{5000, " b  b "}, {1234, "a"}, {9000, "  "}})
	if p != "a\nb b" || s != "[00:01.23]a\n[00:05.00]b b" {
		t.Fatalf("%q %q", p, s)
	}
	if !strings.HasPrefix(Stamp(61230), "[01:01.23]") {
		t.Fatal(Stamp(61230))
	}
}
