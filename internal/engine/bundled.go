//go:build bundled

package engine

import (
	"embed"
	"io"
	"os"
	"path/filepath"

	"github.com/grgoruzicanin/pi-sandbox/internal/release"
	msb "github.com/superradcompany/microsandbox/sdk/go"
)

//go:embed assets/msb-* assets/libkrunfw-*
var assets embed.FS

func provision(dir string, pair [2]release.Asset) (msb.ResolvedRuntime, error) {
	var r msb.ResolvedRuntime
	if err := os.MkdirAll(dir, 0700); err != nil {
		return r, err
	}
	r.MSBPath = filepath.Join(dir, "msb"+filepath.Ext(pair[0].Name))
	r.LibkrunfwPath = filepath.Join(dir, "libkrunfw"+filepath.Ext(pair[1].Name))
	for i, path := range []string{r.MSBPath, r.LibkrunfwPath} {
		if err := extract(pair[i], path); err != nil {
			return r, err
		}
	}
	return r, nil
}

func extract(a release.Asset, path string) error {
	if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() && verify(path, a) == nil {
		return os.Chmod(path, 0700)
	}
	src, err := assets.Open("assets/" + a.Name)
	if err != nil {
		return err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(filepath.Dir(path), ".extract-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = a.Verify(io.TeeReader(src, tmp))
	if err == nil {
		err = tmp.Chmod(0700)
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(tmp.Name(), path); err != nil && verify(path, a) != nil {
		return err
	}
	return nil
}
