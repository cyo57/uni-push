// Build and sign a plugin archive offline. Private key files must remain outside the source tree.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"runtime"
	"strings"
	"unipush/internal/plugin"
)

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func main() {
	enc := base64.StdEncoding
	if len(os.Args) == 3 && os.Args[1] == "keygen" {
		pub, key, e := ed25519.GenerateKey(rand.Reader)
		must(e)
		f, e := os.OpenFile(os.Args[2], os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		must(e)
		_, e = f.WriteString(enc.EncodeToString(key))
		must(e)
		must(f.Close())
		fmt.Println("PLUGIN_PUBLIC_KEY=" + enc.EncodeToString(pub))
		return
	}
	if len(os.Args) < 3 {
		fmt.Println("pack keygen private.key | pack private.key manifest.yaml [executable]")
		os.Exit(2)
	}
	key, e := os.ReadFile(os.Args[1])
	must(e)
	priv, e := enc.DecodeString(strings.TrimSpace(string(key)))
	must(e)
	if len(priv) != ed25519.PrivateKeySize {
		panic("bad key")
	}
	src, e := os.ReadFile(os.Args[2])
	must(e)
	m, e := plugin.Parse(src)
	must(e)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	part, e := w.Create("manifest.yaml")
	must(e)
	_, e = part.Write(src)
	must(e)
	if m.Runtime == "process" {
		if len(os.Args) < 4 {
			panic("process plugin requires executable")
		}
		for _, arg := range os.Args[3:] {
			arch, file, hasArch := strings.Cut(arg, "=")
			if !hasArch {
				arch = runtime.GOARCH
				file = arg
			}
			if arch != "amd64" && arch != "arm64" {
				panic("unsupported arch")
			}
			b, e := os.ReadFile(file)
			must(e)
			part, e = w.Create(fmt.Sprintf("bin/linux-%s/plugin", arch))
			must(e)
			_, e = part.Write(b)
			must(e)
		}
	}
	must(w.Close())
	must(os.MkdirAll("dist", 0700))
	name := "dist/" + m.ID + "-" + m.Version + ".upkg"
	must(os.WriteFile(name, buf.Bytes(), 0600))
	fmt.Println(name)
	sig := enc.EncodeToString(ed25519.Sign(priv, buf.Bytes()))
	must(os.WriteFile(name+".sig", []byte(sig+"\n"), 0644))
	must(os.WriteFile("dist/PLUGIN_PUBLIC_KEY.txt", []byte(enc.EncodeToString(ed25519.PrivateKey(priv).Public().(ed25519.PublicKey))+"\n"), 0644))
	fmt.Println(name + ".sig")
}
