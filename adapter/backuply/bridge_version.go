package backuply

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// testedBridgeVersions is the Backuply version allowlist for the WHM panel
// bridge. The bridge parses undocumented admin forms, so it must fail closed
// on any Backuply release that has not been tested. Override with
// BACKUPLY_BRIDGE_VERSIONS="1.3.8,1.3.9" only after testing those versions.
var defaultBridgeVersions = []string{"1.3.8"}

func bridgeVersionList() []string {
	raw := strings.TrimSpace(os.Getenv("BACKUPLY_BRIDGE_VERSIONS"))
	if raw == "" {
		return defaultBridgeVersions
	}
	out := []string{}
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return defaultBridgeVersions
	}
	return out
}

func bridgeVersionAllowed(ver string) bool {
	for _, v := range bridgeVersionList() {
		if v == ver {
			return true
		}
	}
	return false
}

// ensureBridgeVersion probes Backuply once (the first state collection usually
// has already cached the version) and rejects the panel bridge when the
// version is not on the tested allowlist.
func (r *Real) ensureBridgeVersion(ctx context.Context) error {
	r.bridgeVerOnce.Do(func() {
		ver := strings.TrimSpace(r.observedVer)
		if ver == "" {
			out, _, err := r.run(ctx, "-v")
			if err == nil {
				ver = ParseVersion(out)
				if ver == "" {
					ver = strings.TrimSpace(out)
				}
			}
			if ver == "" {
				r.bridgeVerText = "unknown"
				r.bridgeVerOK = false
				return
			}
		}
		r.bridgeVerText = ver
		r.bridgeVerOK = bridgeVersionAllowed(ver)
	})
	if !r.bridgeVerOK {
		return fmt.Errorf("backuply: panel bridge disabled for Backuply version %q (tested: %s; set BACKUPLY_BRIDGE_VERSIONS to allow it)", r.bridgeVerText, strings.Join(bridgeVersionList(), ", "))
	}
	return nil
}

// ErrBridgeDisabled reports that the panel bridge was refused because the
// installed Backuply version is not allowlisted.
var ErrBridgeDisabled = errors.New("backuply: panel bridge disabled")
