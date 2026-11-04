package access

import bctx "github.com/ncmink/biebie-protocol/context"

// VPNProfiles drops SSH tunnel entries from a Tobiro profile list.
//
// Clusters need the VPN (or standalone access path) that carries the customer
// network. Port forwards from an SSH tunnel child are picked up from that VPN's
// status once it is up.
func VPNProfiles(profiles []bctx.AccessProfile) []bctx.AccessProfile {
	if len(profiles) == 0 {
		return profiles
	}
	out := make([]bctx.AccessProfile, 0, len(profiles))
	for _, p := range profiles {
		if p.Kind == "ssh" {
			continue
		}
		out = append(out, p)
	}
	return out
}
