package sdk

import (
	"encoding/json"
	"testing"
)

func TestSchema(t *testing.T) {
	var s Schema
	json.Unmarshal([]byte(`{"type":"object","properties":{"enabled":{"type":"boolean"},"limit":{"type":"integer","minimum":2},"groups":{"type":"array","items":{"enum":["a","b"]}}},"required":["enabled"],"if":{"properties":{"enabled":{"const":true}}},"then":{"required":["groups"]}}`), &s)
	m := Manifest{Schemas: map[string]Schema{"target": s}}
	for _, x := range []struct {
		v  map[string]string
		ok bool
	}{
		{map[string]string{"enabled": "false"}, true}, {map[string]string{"enabled": "true"}, false}, {map[string]string{"enabled": "true", "groups": `["a","b"]`}, true}, {map[string]string{"enabled": "false", "limit": "1"}, false},
	} {
		if (m.Validate("target", x.v) == nil) != x.ok {
			t.Fatal(x.v)
		}
	}
	s["$ref"] = "https://example.org/external"
	if _, e := s.compile(); e == nil {
		t.Fatal("remote schema accepted")
	}
}
