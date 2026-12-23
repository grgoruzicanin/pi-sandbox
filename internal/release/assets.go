// Package release pins the upstream release assets independently of the download.
package release

import (
	"crypto/sha256"
	"fmt"
	"io"
	"runtime"

	msb "github.com/superradcompany/microsandbox/sdk/go"
)

type Asset struct {
	Name, SHA256 string
}

func (a Asset) Verify(r io.Reader) error {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != a.SHA256 {
		return fmt.Errorf("checksum mismatch: %s", a.Name)
	}
	return nil
}

// Order: executable, firmware. A new SDK cannot silently use stale assets.
func Pair() ([2]Asset, error) {
	if msb.SDKVersion() != "0.8.7" {
		return [2]Asset{}, fmt.Errorf("no pinned checksums for SDK %s", msb.SDKVersion())
	}
	pins := map[string][2]Asset{
		"linux/amd64": {
			{"msb-linux-x86_64", "bb2eca72f33bd845c65c7f693d4e12a2e1c0bab3d6c931aef84af6173b15fc5e"},
			{"libkrunfw-linux-x86_64.so", "2b7ac057570c7b83ea418ddb88e5b6f1767427c3bf341837cc47123fdc83e161"},
		},
		"linux/arm64": {
			{"msb-linux-aarch64", "56130a88978547d97e783e84ac5a95670d3a574d8d954c0c52fb52ba713185f9"},
			{"libkrunfw-linux-aarch64.so", "652f4d827cd4c86457d56bd4530a16dd2304afd6f080e12e8f4137bb83637abd"},
		},
		"darwin/arm64": {
			{"msb-darwin-aarch64", "5f2392c9ff838fb6df111d9c178592b5362c57eb29401ebdb0f04c6d58fed1ac"},
			{"libkrunfw-darwin-aarch64.dylib", "ffce321daf9a1d17c4d6fe6d54104ccce45815630ae6daa81e281050d8055da7"},
		},
		"windows/amd64": {
			{"msb-windows-x86_64.exe", "05f8fc16dcd0a680a87b9c18c8cd28ab97f63e4a42e9c97cd6b2ef63750e78ac"},
			{"libkrunfw-windows-x86_64.dll", "3a9d045972633a3a4cccff1afa57bc6036c0febb0f20ceff4561bb06a5013435"},
		},
		"windows/arm64": {
			{"msb-windows-aarch64.exe", "890a81e31998316a54376a9ad820422c71f19c236f01660af0eea4c3ac81184b"},
			{"libkrunfw-windows-aarch64.dll", "9ce453879c0daeacff3cd0462bb99f7bd2c38f8b325c5666a88d26d0beaf1260"},
		},
	}
	key := runtime.GOOS + "/" + runtime.GOARCH
	pair, ok := pins[key]
	if !ok {
		return pair, fmt.Errorf("no pinned runtime for %s", key)
	}
	return pair, nil
}
