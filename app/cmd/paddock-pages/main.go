// Command paddock-pages signs and publishes page bundles for hot updates.
//
//	paddock-pages keygen -out app/keys/dev-pages
//	paddock-pages publish -dir app/bundle/dist -key app/keys/dev-pages.key \
//	    -version 1.1.0 -min-shell 1.0.0 -channel stable -out feed/
//	paddock-pages serve -dir feed/ -addr 127.0.0.1:8765
//
// publish writes pages-<version>.zip and <channel>.json into -out, the
// directory a feed URL serves (a static host, the Hub, a CDN).
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"paddock/internal/hotupdate"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "keygen":
		fs := flag.NewFlagSet("keygen", flag.ExitOnError)
		out := fs.String("out", "pages", "path prefix of the key files (.key, .pub)")
		_ = fs.Parse(os.Args[2:])
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		check(err)
		check(os.MkdirAll(filepath.Dir(*out), 0o755))
		check(os.WriteFile(*out+".key", []byte(base64.StdEncoding.EncodeToString(priv.Seed())+"\n"), 0o600))
		check(os.WriteFile(*out+".pub", []byte(base64.StdEncoding.EncodeToString(pub)+"\n"), 0o644))
		fmt.Printf("public key: %s\n", base64.StdEncoding.EncodeToString(pub))
	case "publish":
		fs := flag.NewFlagSet("publish", flag.ExitOnError)
		dir := fs.String("dir", "bundle/dist", "the built pages")
		keyPath := fs.String("key", "", "the private key file")
		version := fs.String("version", "", "the bundle's version")
		minShell := fs.String("min-shell", "1.0.0", "the oldest shell that runs it")
		channel := fs.String("channel", "stable", "stable or beta")
		notes := fs.String("notes", "", "release notes")
		out := fs.String("out", "feed", "the feed directory")
		_ = fs.Parse(os.Args[2:])
		if *version == "" || *keyPath == "" {
			log.Fatal("publish needs -version and -key")
		}
		b, err := os.ReadFile(*keyPath)
		check(err)
		priv, err := hotupdate.ParsePrivateKey(string(b))
		check(err)
		m, err := hotupdate.Publish(*dir, *out, hotupdate.Manifest{Version: *version, MinShell: *minShell, Channel: *channel, Notes: *notes}, priv)
		check(err)
		j, _ := json.MarshalIndent(m, "", "  ")
		fmt.Println(string(j))
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		dir := fs.String("dir", "feed", "the feed directory")
		addr := fs.String("addr", "127.0.0.1:8765", "where to listen")
		_ = fs.Parse(os.Args[2:])
		log.Printf("serving %s at http://%s/", *dir, *addr)
		h := http.FileServer(http.Dir(*dir))
		log.Fatal(http.ListenAndServe(*addr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			log.Printf("%s %s", r.Method, r.URL.Path)
			w.Header().Set("Cache-Control", "no-cache")
			h.ServeHTTP(w, r)
		})))
	default:
		usage()
	}
}

func usage() {
	log.Fatal("usage: paddock-pages keygen|publish|serve [flags]")
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
