// Command sign-sums signs a release's SHA256SUMS with the updater key, for
// the CLI's self-update (internal/selfupdate): Ed25519 over the file's
// SHA-256, base64, written next to it as SHA256SUMS.sig.
//
//	MYGO_UPDATER_PRIVATE_KEY=… go run ./scripts/sign-sums SHA256SUMS
//
// The key is the 64-byte private key in base64, as mygo keeps it; its
// public half must be the one compiled into Paddock (updates.publicKey of
// app/mygo.json), or nothing is written.
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"

	"paddock/internal/selfupdate"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: MYGO_UPDATER_PRIVATE_KEY=… sign-sums SHA256SUMS")
		os.Exit(2)
	}
	if err := sign(os.Args[1], os.Getenv("MYGO_UPDATER_PRIVATE_KEY"), selfupdate.Key()); err != nil {
		fmt.Fprintln(os.Stderr, "sign-sums:", err)
		os.Exit(1)
	}
	fmt.Println("signed", os.Args[1], "->", os.Args[1]+".sig")
}

// sign writes path.sig, the signature of path by the private key in
// keyText, whose public half must be want.
func sign(path, keyText string, want ed25519.PublicKey) error {
	keyText = strings.TrimSpace(keyText)
	if keyText == "" {
		return errors.New("MYGO_UPDATER_PRIVATE_KEY is not set")
	}
	b, err := base64.StdEncoding.DecodeString(keyText)
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return errors.New("MYGO_UPDATER_PRIVATE_KEY is not a base64 Ed25519 private key of 64 bytes")
	}
	key := ed25519.PrivateKey(b)
	if !key.Public().(ed25519.PublicKey).Equal(want) {
		return errors.New("the key does not match Paddock's release public key (updates.publicKey in app/mygo.json)")
	}
	sums, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(sums))) == 0 {
		return fmt.Errorf("%s is empty", path)
	}
	sig := selfupdate.SignSums(key, sums)
	if err := selfupdate.VerifySums(want, sums, sig); err != nil {
		return err
	}
	return os.WriteFile(path+".sig", []byte(sig+"\n"), 0o644)
}
