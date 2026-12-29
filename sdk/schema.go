package sdk

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Complex properties are carried as JSON strings in v1's string map.
type Schema map[string]any
type localOnly struct{}

func (localOnly) Load(string) (any, error) { return nil, errors.New("schema references must be local") }
func (s Schema) compile() (*jsonschema.Schema, error) {
	if s["type"] != "object" {
		return nil, errors.New("插件配置根节点必须是对象")
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft7)
	c.UseLoader(localOnly{})
	c.AssertFormat()
	b, e := json.Marshal(s)
	if e != nil {
		return nil, e
	}
	var v any
	if e = json.Unmarshal(b, &v); e != nil {
		return nil, e
	}
	const uri = "https://unipush.invalid/schema"
	if e = c.AddResource(uri, v); e != nil {
		return nil, e
	}
	return c.Compile(uri)
}
func (m Manifest) Validate(group string, v map[string]string) error {
	s := m.Schemas[group]
	if s == nil {
		return map[string]Fields{"credential": m.Credential, "target": m.Target, "settings": m.Settings}[group].Check(v)
	}
	schema, e := s.compile()
	if e != nil {
		return errors.New("插件 Schema 无效")
	}
	props, _ := s["properties"].(map[string]any)
	input := map[string]any{}
	for k, val := range v {
		if len(val) > 65536 {
			return errors.New("配置字段过长")
		}
		def, _ := props[k].(map[string]any)
		switch def["type"] {
		case "number", "integer", "boolean", "array", "object":
			var typed any
			if json.Unmarshal([]byte(val), &typed) != nil {
				return fmt.Errorf("字段 %s 类型错误", k)
			}
			input[k] = typed
		default:
			input[k] = val
		}
	}
	if e = schema.Validate(input); e != nil {
		return errors.New("配置不符合插件 JSON Schema，请检查必填字段、格式和取值范围")
	}
	return nil
}
