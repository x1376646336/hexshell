package store

import (
	"hexshell/internal/model"
	"testing"
)

func TestTunnelDuplicateAndConflictingBindings(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertAsset(model.Asset{ID: "a"}); err != nil {
		t.Fatal(err)
	}
	rule := model.Tunnel{Type: model.TunnelLocalSOCKS5, BindIP: "127.0.0.1", BindPort: 1088}
	saved, err := s.UpsertTunnel("a", rule)
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"127.0.0.1", "", "0.0.0.0"} {
		duplicate := rule
		duplicate.BindIP = ip
		if _, err := s.UpsertTunnel("a", duplicate); err == nil {
			t.Fatalf("accepted duplicate binding %q", ip)
		}
	}
	local := rule
	local.Type = model.TunnelLocal
	local.TargetHost = "localhost"
	local.TargetPort = 80
	if _, err := s.UpsertTunnel("a", local); err == nil {
		t.Fatal("SOCKS and TCP forwards must not share a listener")
	}
	saved.Note = "edited"
	if _, err := s.UpsertTunnel("a", saved); err != nil {
		t.Fatal(err)
	}
	remote := rule
	remote.Type = model.TunnelRemoteSOCKS5
	if _, err := s.UpsertTunnel("a", remote); err != nil {
		t.Fatalf("remote namespace: %v", err)
	}
	asset, _ := s.GetAsset("a")
	if len(asset.Tunnels) != 2 || asset.Tunnels[0].Note != "edited" {
		t.Fatalf("unexpected saved rules: %+v", asset.Tunnels)
	}
}

func TestAssetSaveAndImportRejectDuplicateTunnels(t *testing.T) {
	s, _ := New(t.TempDir())
	rules := []model.Tunnel{
		{ID: "first", Type: model.TunnelLocalSOCKS5, BindPort: 1088},
		{ID: "second", Type: model.TunnelLocalSOCKS5, BindIP: "127.0.0.1", BindPort: 1088},
	}
	if err := s.UpsertAsset(model.Asset{ID: "bad", Tunnels: rules}); err == nil {
		t.Fatal("accepted duplicate asset rules")
	}
	if err := s.UpsertAssetsBatch([]model.Asset{{ID: "good"}, {ID: "bad", Tunnels: rules}}); err == nil {
		t.Fatal("accepted duplicate imported rules")
	}
	assets, _ := s.ListAssets()
	if len(assets) != 0 {
		t.Fatal("failed batch partially committed")
	}
}
