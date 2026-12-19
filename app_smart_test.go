package main

import (
	"testing"

	"github.com/oboo/moho/internal/mihomo"
	"github.com/oboo/moho/internal/routes"
)

func TestSmartProxyHelpers(t *testing.T) {
	p := mihomo.Proxy{Name: "HK Smart", Type: "Smart", Now: mihomo.SmartPlaceholder, All: []string{"HK-01", "HK-02"}, UseLightGBM: true}
	if !p.IsSmart() || !p.SmartAuto() {
		t.Fatalf("expected smart auto: %+v", p)
	}
	pinned := mihomo.Proxy{Name: "HK Smart", Type: "Smart", Now: "HK-01", Fixed: "HK-01", All: []string{"HK-01", "HK-02"}}
	if !pinned.IsSmart() || pinned.SmartAuto() {
		t.Fatalf("expected smart pinned (not auto): %+v", pinned)
	}
	ut := mihomo.Proxy{Name: "HK Auto", Type: "URLTest", Now: "HK-01"}
	if ut.IsSmart() || ut.SmartAuto() {
		t.Fatalf("did not expect smart: %+v", ut)
	}
}

func TestCurrentNodeNeverReturnsSmartPlaceholder(t *testing.T) {
	px := map[string]mihomo.Proxy{
		"国外穿墙": {Name: "国外穿墙", Type: "Selector", Now: "香港自动(Smart)"},
		"香港自动(Smart)": {
			Name: "香港自动(Smart)", Type: "Smart", Now: mihomo.SmartPlaceholder,
			All: []string{"HK-01", "HK-02"},
		},
		"HK-01": {Name: "HK-01", Type: "AnyTLS", History: []mihomo.History{{Delay: 52}}},
		"HK-02": {Name: "HK-02", Type: "AnyTLS", History: []mihomo.History{{Delay: 88}}},
	}
	r := routes.Route{ID: "default", Name: "国外穿墙"}
	if got := currentNode(px, r); got != "" {
		t.Fatalf("currentNode returned %q, want empty instead of Smart placeholder", got)
	}
	groups := []GroupView{
		{Name: "国外穿墙", Kind: "select", Now: "香港自动(Smart)"},
		{Name: "香港自动(Smart)", Kind: "smart", SmartAuto: true, BestNode: "HK-01", BestDelay: 52, AliveCount: 2, TestedCount: 2},
	}
	sg, ok := smartRouteGroup(groups, "国外穿墙", px)
	if !ok || sg.Name != "香港自动(Smart)" || sg.BestNode != "HK-01" || sg.BestDelay != 52 {
		t.Fatalf("smartRouteGroup = %+v, ok=%v", sg, ok)
	}
	best, bok := bestGroupMemberDelay("香港自动(Smart)", px, 0)
	if !bok || best != 52 {
		t.Fatalf("bestGroupMemberDelay = %d, ok=%v", best, bok)
	}
}
