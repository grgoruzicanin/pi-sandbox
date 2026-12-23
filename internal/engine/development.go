//go:build !bundled

package engine

import (
	"context"

	"github.com/grgoruzicanin/pi-sandbox/internal/release"
	msb "github.com/superradcompany/microsandbox/sdk/go"
)

func provision(dir string, pair [2]release.Asset) (msb.ResolvedRuntime, error) {
	r, err := msb.EnsureRuntime(context.Background(), msb.RuntimeConfig{Home: dir}, msb.InstallOptions{Version: msb.SDKVersion()})
	if err != nil {
		return r, err
	}
	// EnsureRuntime accepts existing pairs regardless of their version.
	if err := verify(r.MSBPath, pair[0]); err != nil {
		return r, err
	}
	return r, verify(r.LibkrunfwPath, pair[1])
}
