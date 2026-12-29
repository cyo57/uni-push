package sdk

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

type Field struct {
	Title       string   `json:"title" yaml:"title"`
	Type        string   `json:"type" yaml:"type"`
	Optional    bool     `json:"optional,omitempty" yaml:"optional"`
	Options     []string `json:"options,omitempty" yaml:"options"`
	Description string   `json:"description,omitempty" yaml:"description"`
}
type Fields map[string]Field

func (f Fields) Check(v map[string]string) error {
	for k, x := range f {
		s := strings.TrimSpace(v[k])
		if !x.Optional && s == "" {
			return fmt.Errorf("请填写%s", x.Title)
		}
		if s == "" {
			continue
		}
		if len(s) > 4096 {
			return errors.New("字段过长")
		}
		if len(x.Options) > 0 {
			ok := false
			for _, o := range x.Options {
				if s == o {
					ok = true
				}
			}
			if !ok {
				return errors.New("选项无效")
			}
		}
	}
	for k := range v {
		if _, ok := f[k]; !ok {
			return errors.New("未知字段")
		}
	}
	return nil
}

type HTTP struct {
	URL     string            `json:"url" yaml:"url"`
	Headers map[string]string `json:"headers" yaml:"headers"`
	Bodies  map[string]string `json:"bodies" yaml:"bodies"`
	Success string            `json:"success" yaml:"success"`
	Sign    string            `json:"sign" yaml:"sign"`
}
type Manifest struct {
	Author      string            `json:"author" yaml:"author"`
	Description string            `json:"description" yaml:"description"`
	Icon        string            `json:"icon" yaml:"icon"`
	Schemas     map[string]Schema `json:"schemas,omitempty" yaml:"schemas"`
	ID          string            `json:"id" yaml:"id"`
	Name        string            `json:"name" yaml:"name"`
	Version     string            `json:"version" yaml:"version"`
	Runtime     string            `json:"runtime" yaml:"runtime"`
	Protocol    int               `json:"protocol" yaml:"protocol"`
	Credential  Fields            `json:"credential" yaml:"credential"`
	Target      Fields            `json:"target" yaml:"target"`
	Settings    Fields            `json:"settings" yaml:"settings"`
	Messages    []string          `json:"messages" yaml:"messages"`
	HTTP        HTTP              `json:"-" yaml:"http"`
}

func (m Manifest) Check() error {
	if !regexp.MustCompile("^[a-z][a-z0-9-]{1,48}$").MatchString(m.ID) || !regexp.MustCompile("^[0-9]+[.][0-9]+[.][0-9]+$").MatchString(m.Version) || m.Protocol != 1 || m.Name == "" || len(m.Messages) == 0 {
		return errors.New("插件描述无效")
	}
	for key, s := range m.Schemas {
		if key != "credential" && key != "target" && key != "settings" {
			return errors.New("未知配置分组")
		}
		if _, e := s.compile(); e != nil {
			return fmt.Errorf("%s Schema 无效", key)
		}
	}
	switch m.Runtime {
	case "process":
	case "http":
		u, e := url.Parse(m.HTTP.URL)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(u.Host, "{}") {
			return errors.New("请指定固定 HTTPS 主机")
		}
		for _, t := range m.Messages {
			if m.HTTP.Bodies[t] == "" {
				return errors.New("缺少请求模板")
			}
		}
	default:
		return errors.New("未知插件类型")
	}
	return nil
}
