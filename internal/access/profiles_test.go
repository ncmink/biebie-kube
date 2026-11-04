package access

import (
	"testing"

	bctx "github.com/ncmink/biebie-protocol/context"
)

func TestVPNProfilesDropsSSHTunnels(t *testing.T) {
	in := []bctx.AccessProfile{
		{ID: "1", Name: "Corp VPN", Kind: "vpn"},
		{ID: "2", Name: "Bastion", Kind: "ssh"},
		{ID: "3", Name: "Legacy", Kind: ""},
	}
	got := VPNProfiles(in)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].ID != "1" || got[1].ID != "3" {
		t.Fatalf("got = %+v", got)
	}
}
