package inventory

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestLimitNamesIsGroupsAndHosts(t *testing.T) {
	raw := map[string]json.RawMessage{
		"_meta": json.RawMessage(`{}`),
		"all":   json.RawMessage(`{"children":["web"]}`),
		"web":   json.RawMessage(`{"hosts":["web2","web1"]}`),
	}
	want := []string{"all", "web", "web1", "web2"}
	if got := LimitNames(raw); !reflect.DeepEqual(got, want) {
		t.Errorf("LimitNames = %v, want %v", got, want)
	}
}
