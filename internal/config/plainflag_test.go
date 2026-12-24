package config

import (
	"reflect"
	"testing"
)

func TestExtractPlainFlag(t *testing.T) {
	plain, rest := ExtractPlainFlag([]string{"-i", "h,", "--plain", "site.yml", "--plain"})
	if !plain || !reflect.DeepEqual(rest, []string{"-i", "h,", "site.yml"}) {
		t.Errorf("got %v %v", plain, rest)
	}
	plain, rest = ExtractPlainFlag([]string{"site.yml"})
	if plain || !reflect.DeepEqual(rest, []string{"site.yml"}) {
		t.Errorf("got %v %v", plain, rest)
	}
}

func TestHasPlainFlag(t *testing.T) {
	if !HasPlainFlag([]string{"web", "--plain"}) || HasPlainFlag([]string{"web"}) {
		t.Error("HasPlainFlag wrong")
	}
}
