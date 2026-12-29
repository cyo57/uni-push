package core

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

func TestFlow(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL")
	}
	root, e := gorm.Open(postgres.Open(url))
	if e != nil {
		t.Fatal(e)
	}
	schema := "test_" + randID()
	if e = root.Exec("CREATE SCHEMA " + schema).Error; e != nil {
		t.Fatal(e)
	}
	defer root.Exec("DROP SCHEMA " + schema + " CASCADE")
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	t.Setenv("DATABASE_URL", url+sep+"search_path="+schema)
	t.Setenv("MASTER_KEY", base64.StdEncoding.EncodeToString(random(32)))
	t.Setenv("ADMIN_EMAIL", "admin@example.com")
	t.Setenv("ADMIN_PASSWORD", "first-password-123")
	dir := t.TempDir()
	if b, e := exec.Command("go", "build", "-o", dir+"/bin/adapter", "testdata/mock.go").CombinedOutput(); e != nil {
		t.Fatal(string(b))
	}
	t.Chdir(dir)
	os.Mkdir("plugins", 0700)
	os.WriteFile("plugins/mock.yaml", []byte("id: mock\nname: Mock\nversion: 1.0.0\nprotocol: 1\nruntime: process\nmessages: [text, file]\ncredential:\n  token: {title: token}\ntarget:\n  name: {title: name}\n"), 0600)
	a, e := New()
	if e != nil {
		t.Fatal(e)
	}
	defer a.plugins.Close()
	h := a.Router(fstest.MapFS{})
	cookie, token, idem := "", "", ""
	request := func(path, body string, code int) map[string]any {
		method := "POST"
		if body == "" {
			method = "GET"
		}
		ct := "application/json"
		if body == "upload" {
			var b bytes.Buffer
			w := multipart.NewWriter(&b)
			f, _ := w.CreateFormFile("file", "test.txt")
			f.Write([]byte("binary"))
			w.Close()
			ct = w.FormDataContentType()
			body = b.String()
		}
		r := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", ct)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "session", Value: cookie})
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Idempotency-Key", idem)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s: want %d got %d %s", path, code, w.Code, w.Body)
		}
		if cc := w.Result().Cookies(); len(cc) > 0 {
			cookie = cc[0].Value
		}
		x := map[string]any{}
		json.Unmarshal(w.Body.Bytes(), &x)
		return x
	}
	request("auth/login", `{"email":"admin@example.com","password":"first-password-123"}`, 200)
	request("auth/email", `{"kind":"register","email":"closed@example.org"}`, 400)
	a.DB.Model(&Setting{}).Where("id=?", "main").Updates(map[string]any{"registration": true, "host": "smtp.example.org"})
	var link string
	a.mailer = func(_ Setting, to, title, text string) error { link = strings.Split(text, "&token=")[1]; return nil }
	request("auth/email", `{"kind":"register","email":"someone@example.org"}`, 200)
	finish := fmt.Sprintf(`{"token":"%s","password":"a-test-password"}`, link)
	request("auth/finish", finish, 200)
	request("auth/finish", finish, 400)
	original := cookie
	request("auth/login", `{"email":"someone@example.org","password":"a-test-password"}`, 200)
	request("admin/v1/users", "", 403)
	request("auth/email", `{"kind":"reset","email":"someone@example.org"}`, 200)
	request("auth/finish", fmt.Sprintf(`{"token":"%s","password":"another-test-pass"}`, link), 200)
	request("console/v1/me", "", 401)
	request("auth/login", `{"email":"someone@example.org","password":"another-test-pass"}`, 200)
	cookie = original
	a.mailer = func(_ Setting, to, title, text string) error { link = strings.Split(text, "\n")[1]; return nil }
	request("console/v1/account", `{"email":"admin2@example.org","password":"first-password-123"}`, 200)
	request("auth/finish", fmt.Sprintf(`{"token":"%s","password":"another-test-pass"}`, link), 400)
	request("console/v1/account", fmt.Sprintf(`{"email":"admin2@example.org","password":"first-password-123","code":"%s"}`, link), 200)
	if request("console/v1/me", "", 200)["Email"] != "admin2@example.org" {
		t.Fatal("email unchanged")
	}
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	t.Setenv("PLUGIN_PUBLIC_KEY", base64.StdEncoding.EncodeToString(public))
	install := func(version string) {
		var archive, body bytes.Buffer
		z := zip.NewWriter(&archive)
		part, _ := z.Create("manifest.yaml")
		fmt.Fprintf(part, "id: demo\nname: Demo\nversion: %s\nprotocol: 1\nruntime: http\nmessages: [text]\nhttp:\n  url: https://example.org/post\n  bodies:\n    text: '{\"text\":\"{{message.full}}\"}'\n", version)
		z.Close()
		writer := multipart.NewWriter(&body)
		f, _ := writer.CreateFormFile("package", "demo.upkg")
		f.Write(archive.Bytes())
		writer.WriteField("signature", base64.StdEncoding.EncodeToString(ed25519.Sign(private, archive.Bytes())))
		writer.Close()
		r := httptest.NewRequest("POST", "/api/admin/v1/plugins/new/install", &body)
		r.Header.Set("Content-Type", writer.FormDataContentType())
		r.AddCookie(&http.Cookie{Name: "session", Value: cookie})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal("install", w.Code, w.Body)
		}
		m, p, e := a.manifest("demo")
		if e != nil || !p.Enabled || m.Version != version {
			t.Fatal("version not active")
		}
	}
	install("1.0.0")
	install("1.1.0")
	request("admin/v1/plugins/demo/rollback", "{}", 200)
	if m, _, _ := a.manifest("demo"); m.Version != "1.0.0" {
		t.Fatal("rollback failed")
	}
	request("admin/v1/plugins/demo/remove", "{}", 200)
	if _, _, e := a.manifest("demo"); e == nil {
		t.Fatal("uninstall failed")
	}
	cr := request("console/v1/credentials", `{"Name":"test","PluginID":"mock","Secret":{"token":"demo"}}`, 200)["ID"]
	channel := func(name string) string {
		return request("console/v1/channels", fmt.Sprintf(`{"Name":"%s","CredentialID":"%s","Target":{"name":"%s"},"Enabled":true}`, name, cr, name), 200)["ID"].(string)
	}
	id, other := channel("ok"), channel("fail")
	token = request("console/v1/keys", fmt.Sprintf(`{"Name":"k","Channels":["%s","%s"],"Rate":10,"Enabled":true}`, id, other), 200)["secret"].(string)
	request("v1/messages", `{"content":"denied","channels":["other"]}`, 403)
	idem = "one"
	msg := request("v1/messages", `{"content":"hello"}`, 202)["message_id"].(string)
	if request("v1/messages", `{"content":"hello"}`, 202)["message_id"] != msg {
		t.Fatal("not idempotent")
	}
	request("v1/messages", `{"content":"different"}`, 409)
	idem = ""
	drain := func() {
		for a.job(context.Background()) {
		}
	}
	check := func(id, state string) {
		t.Helper()
		r := request("v1/messages/"+id, "", 200)
		if r["status"] != state {
			t.Fatal(r)
		}
	}
	// Process restart after enqueue must not lose pending deliveries.
	a.plugins.Close()
	restarted, e := New()
	if e != nil {
		t.Fatal(e)
	}
	a = restarted
	defer a.plugins.Close()
	h = a.Router(fstest.MapFS{})
	drain()
	check(msg, "partial_success")
	file := request("v1/files", "upload", 201)["file_id"]
	msg = request("v1/messages", fmt.Sprintf(`{"type":"file","file_id":"%s","channels":["%s"]}`, file, id), 202)["message_id"].(string)
	drain()
	check(msg, "success")
	msg = request("v1/messages", fmt.Sprintf(`{"content":"retry","channels":["%s"]}`, id), 202)["message_id"].(string)
	drain()
	check(msg, "processing")
	a.DB.Exec("UPDATE deliveries SET next=now() WHERE status='retrying'")
	drain()
	check(msg, "success")
	msg = request("v1/messages", fmt.Sprintf(`{"content":"hold","channels":["%s"]}`, id), 202)["message_id"].(string)
	request("admin/v1/plugins/mock/disable", "{}", 200)
	drain()
	check(msg, "processing")
	held := msg
	msg = request("v1/messages", `{"content":"paused"}`, 202)["message_id"].(string)
	check(msg, "failed")
	request("admin/v1/plugins/mock/enable", "{}", 200)
	a.DB.Exec("UPDATE deliveries SET next=now() WHERE status='paused'")
	drain()
	check(held, "success")
	msg = request("v1/messages", `{"type":"markdown","content":"no"}`, 202)["message_id"].(string)
	check(msg, "failed")
	// Exceed the connection pool with duplicate requests and backlog a bounded burst.
	a.DB.Model(&Setting{}).Where("id=?", "main").Update("rate", 500)
	a.DB.Model(&Key{}).Where("hash=?", hash(token)).Update("rate", 500)
	run := func(n int, same bool) {
		var wg sync.WaitGroup
		var failed atomic.Int32
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				req := httptest.NewRequest("POST", "/api/v1/messages", strings.NewReader(fmt.Sprintf(`{"channels":["%s"],"content":"burst"}`, id)))
				req.Header.Set("Authorization", "Bearer "+token)
				if same {
					req.Header.Set("Idempotency-Key", "burst")
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != 202 {
					failed.Add(1)
				}
			}(i)
		}
		wg.Wait()
		if failed.Load() != 0 {
			t.Fatalf("%d requests failed", failed.Load())
		}
	}
	run(64, true)
	run(128, false)
	var count int64
	a.DB.Model(&Delivery{}).Where("status='queued'").Count(&count)
	if count != 129 {
		t.Fatal("backlog", count)
	}
	// Simulate a killed worker whose lease has expired.
	a.DB.Exec("UPDATE deliveries SET status='processing',next=now()-interval '1 second' WHERE id=(SELECT id FROM deliveries WHERE status='queued' LIMIT 1)")
	var pool sync.WaitGroup
	for i := 0; i < 16; i++ {
		pool.Add(1)
		go func() { defer pool.Done(); drain() }()
	}
	pool.Wait()
	a.DB.Model(&Delivery{}).Where("message_id IN (SELECT id FROM messages WHERE body->>'content'='burst') AND status='success'").Count(&count)
	if count != 129 {
		t.Fatal("delivered", count)
	}
	request("console/v1/messages?status=success", "", 200)
	request("admin/v1/users", "", 200)
	request("console/v1/stats", "", 200)
	a.DB.Model(&Key{}).Where("hash=?", hash(token)).Update("rate", 1)
	request("v1/messages", `{"content":"over"}`, 429)
	var u = User{Email: "other@example.com"}
	a.DB.Create(&u)
	cookie = randID()
	a.DB.Create(&Session{Row: Row{ID: hash(cookie)}, UserID: u.ID, Expires: time.Now().Add(time.Hour)})
	request("admin/v1/users", "", 403)
	request("console/v1/keys", fmt.Sprintf(`{"Name":"foreign","Channels":["%s"],"Rate":1}`, id), 400)
	token = "invalid"
	request("v1/messages/"+msg, "", 401)
}
