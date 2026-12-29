package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unipush/sdk"
)

func TestTemplate(t *testing.T) {
	raw, _ := os.ReadFile("../../plugins/dingtalk-webhook.yaml")
	m, e := Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	r := &sdk.Request{Credential: map[string]string{"token": "abc&foo=bad", "secret": "sig"}, Type: "text", Content: "hello\"\n{{credential.secret}}"}
	endpoint, body, _, e := render(m.HTTP, r)
	if e != nil || !strings.Contains(endpoint, "abc%26foo%3Dbad&timestamp=") || !strings.Contains(endpoint, "&sign=") {
		t.Fatal("bad endpoint")
	}
	var out struct{ Text struct{ Content string } }
	if json.Unmarshal(body, &out) != nil || out.Text.Content != r.Content {
		t.Fatal("escaping")
	}
}
func TestNoInternalTargets(t *testing.T) {
	for _, s := range []string{"127.0.0.1:80", "[::1]:80", "169.254.169.254:80", "10.0.0.1:443"} {
		if _, e := publicDial(context.Background(), "tcp", s); e == nil {
			t.Fatal(s)
		}
	}
}
func TestPackageSignature(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	public := base64.StdEncoding.EncodeToString(pub)
	raw, _ := os.ReadFile("../../plugins/dingtalk-webhook.yaml")
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, _ := w.Create("manifest.yaml")
	f.Write(raw)
	w.Close()
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, b.Bytes()))
	if _, _, _, e := Unpack(b.Bytes(), sig, public, t.TempDir()); e != nil {
		t.Fatal(e)
	}
	b.WriteByte(0)
	if _, _, _, e := Unpack(b.Bytes(), sig, public, t.TempDir()); e == nil {
		t.Fatal("tampered package accepted")
	}
}
