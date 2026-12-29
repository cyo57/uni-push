package core

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"golang.org/x/crypto/argon2"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"strings"
	"sync"
	"time"
	"unipush/internal/plugin"
)

type Row struct {
	ID        string `gorm:"primaryKey"`
	CreatedAt time.Time
}

func (r *Row) BeforeCreate(tx *gorm.DB) error {
	if r.ID == "" {
		r.ID = randID()
	}
	return nil
}

type User struct {
	Row
	Email           string `gorm:"uniqueIndex"`
	Password        string `json:"-"`
	Admin, Disabled bool
	Quota           int
}
type Session struct {
	Row
	UserID  string `gorm:"index"`
	Expires time.Time
}
type Verification struct {
	Row
	Email, Kind string
	Expires     time.Time
}
type Setting struct {
	Row
	Name, URL, Host, Username, From string
	Port                            int
	Password                        string `json:"-"`
	Registration, SSL               bool
	Retention, Rate                 int
}
type Plugin struct {
	Row
	Enabled, Removed bool
	Active, Previous string
	Config           string `json:"-"`
}
type Version struct {
	Row
	PluginID       string
	Manifest, Path string `json:"-"`
	Version        string
}
type Credential struct {
	Row
	UserID, Name, PluginID string
	Secret                 string `json:"-"`
	Revision               int
}
type Channel struct {
	Row
	UserID, Name, CredentialID, PluginID string
	Target                               map[string]string `gorm:"serializer:json;type:jsonb"`
	Enabled                              bool
	Revision                             int
}
type Key struct {
	Row
	UserID, Name, Prefix string
	Hash                 string `json:"-" gorm:"uniqueIndex"`
	Enabled              bool
	Rate                 int
	Expires              *time.Time
	Channels             []string `gorm:"serializer:json;type:jsonb"`
}
type File struct {
	Row
	UserID, KeyID, Name string
	Size                int64
}
type Payload struct {
	ImageURL string                     `json:"image_url"`
	Type     string                     `json:"type"`
	Title    string                     `json:"title"`
	Content  string                     `json:"content"`
	FileID   string                     `json:"file_id"`
	Channels []string                   `json:"channels"`
	Cards    map[string]json.RawMessage `json:"cards"`
}
type Message struct {
	Row
	UserID         string `gorm:"index"`
	KeyID, KeyName string
	Idem, Checksum string  `json:"-"`
	Body           Payload `gorm:"serializer:json;type:jsonb"`
}
type Delivery struct {
	Row
	MessageID                    string    `gorm:"index" json:"message_id"`
	ChannelID                    string    `json:"channel_id"`
	Channel                      string    `json:"channel"`
	Status                       string    `gorm:"index" json:"status"`
	ErrorCode                    string    `json:"error_code,omitempty"`
	Duration                     int64     `json:"duration_ms"`
	Attempts                     int       `json:"attempts"`
	Next                         time.Time `gorm:"index" json:"-"`
	Revision, CredentialRevision int       `json:"-"`
}
type Attempt struct {
	Row
	DeliveryID, Code string
	Duration         int64
}
type Audit struct {
	Row
	Actor, Action, Target, IP, Result string
}
type PluginEvent struct {
	Row
	PluginID string `gorm:"index"`
	Detail   string
}
type App struct {
	mailRoots *x509.CertPool
	DB        *gorm.DB
	crypto    cipher.AEAD
	plugins   plugin.Manager
	adminMu   sync.Mutex
	addr      string
	limiter   sync.Map
	mailer    func(Setting, string, string, string) error
}

func randID() string       { return hex.EncodeToString(random(16)) }
func random(n int) []byte  { b := make([]byte, n); rand.Read(b); return b }
func hash(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func password(s, salt string) string {
	if salt == "" {
		salt = randID()
	}
	return salt + hex.EncodeToString(argon2.IDKey([]byte(s), []byte(salt), 2, 32768, 2, 32))
}
func verify(s, p string) bool {
	return len(p) == 96 && subtle.ConstantTimeCompare([]byte(password(s, p[:32])), []byte(p)) == 1
}
func (a *App) seal(s string) string {
	nonce := random(a.crypto.NonceSize())
	return base64.StdEncoding.EncodeToString(a.crypto.Seal(nonce, nonce, []byte(s), nil))
}
func (a *App) open(s string) string {
	b, e := base64.StdEncoding.DecodeString(s)
	n := a.crypto.NonceSize()
	if e != nil || len(b) < n {
		return ""
	}
	v, _ := a.crypto.Open(nil, b[:n], b[n:], nil)
	return string(v)
}
func encode(v any) string { b, _ := json.Marshal(v); return string(b) }
func decode(s string) map[string]string {
	m := map[string]string{}
	json.Unmarshal([]byte(s), &m)
	return m
}
func (a *App) settings() Setting { var s Setting; a.DB.First(&s, "id = ?", "main"); return s }
func New() (*App, error) {
	key, e := base64.StdEncoding.DecodeString(os.Getenv("MASTER_KEY"))
	if e != nil || len(key) != 32 {
		return nil, errors.New("MASTER_KEY must be base64 encoded 32 bytes")
	}
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	db, e := gorm.Open(postgres.Open(os.Getenv("DATABASE_URL")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		return nil, e
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(40)
	a := &App{DB: db, crypto: gcm, addr: strings.TrimRight(os.Getenv("APP_URL"), "/")}
	if a.addr == "" {
		a.addr = "http://localhost:8080"
	}
	a.mailer = a.send
	a.plugins.Live = map[string]*plugin.Runner{}
	for _, d := range []string{"data/uploads", "data/plugins"} {
		if e = os.MkdirAll(d, 0700); e != nil {
			return nil, e
		}
	}
	e = db.Transaction(func(t *gorm.DB) error {
		if e := t.Exec("SELECT pg_advisory_xact_lock(170170)").Error; e != nil {
			return e
		}
		if e := t.Exec("CREATE TABLE IF NOT EXISTS migrations(version int primary key)").Error; e != nil {
			return e
		}
		var count int64
		t.Table("migrations").Where("version=1").Count(&count)
		if count == 0 {
			if e := t.AutoMigrate(&User{}, &Session{}, &Verification{}, &Setting{}, &Plugin{}, &Version{}, &Credential{}, &Channel{}, &Key{}, &Message{}, &Delivery{}, &Attempt{}, &File{}, &Audit{}); e != nil {
				return e
			}
			if e := t.Exec("CREATE INDEX message_rate ON messages (key_id,created_at); CREATE INDEX message_idem ON messages(key_id,idem) WHERE idem <> ''; INSERT INTO migrations VALUES (1)").Error; e != nil {
				return e
			}
			if e := t.Create(&Setting{Row: Row{ID: "main"}, Name: "UniPush", URL: a.addr, Port: 587, Rate: 60, Retention: 30}).Error; e != nil {
				return e
			}
		}
		if e := t.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_keys_hash ON keys(hash); INSERT INTO migrations VALUES(2) ON CONFLICT DO NOTHING").Error; e != nil {
			return e
		}
		t.Table("migrations").Where("version=3").Count(&count)
		if count == 0 {
			if e := t.AutoMigrate(&Audit{}, &PluginEvent{}); e != nil {
				return e
			}
			if e := t.Exec("CREATE INDEX IF NOT EXISTS idx_attempts_delivery ON attempts(delivery_id); CREATE INDEX IF NOT EXISTS idx_user_messages ON messages(user_id,created_at DESC); INSERT INTO migrations VALUES(3)").Error; e != nil {
				return e
			}
		}
		t.Model(&User{}).Where("admin").Count(&count)
		if count == 0 {
			p := os.Getenv("ADMIN_PASSWORD")
			email := strings.ToLower(os.Getenv("ADMIN_EMAIL"))
			if len(p) < 12 || !strings.Contains(email, "@") {
				return errors.New("set ADMIN_EMAIL and ADMIN_PASSWORD (min 12 chars)")
			}
			return t.Create(&User{Email: email, Admin: true, Password: password(p, "")}).Error
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return a, a.loadPlugins()
}
