// Run from the repository root before building with -tags bundled.
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/grgoruzicanin/pi-sandbox/internal/release"
	msb "github.com/superradcompany/microsandbox/sdk/go"
)

const dir = "internal/engine/assets"

func main() {
	pair, err := release.Pair()
	if err != nil {
		log.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		log.Fatal(err)
	}
	for _, asset := range pair {
		if err := download(asset); err != nil {
			log.Fatal(err)
		}
	}
}

func download(asset release.Asset) error {
	path := filepath.Join(dir, asset.Name)
	if f, err := os.Open(path); err == nil {
		err = asset.Verify(f)
		f.Close()
		if err == nil {
			return nil
		}
	}
	client := http.Client{Timeout: 10 * time.Minute}
	res, err := client.Get("https://github.com/superradcompany/microsandbox/releases/download/v" + msb.SDKVersion() + "/" + asset.Name)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", asset.Name, res.Status)
	}
	f, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = asset.Verify(io.TeeReader(res.Body, f))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
