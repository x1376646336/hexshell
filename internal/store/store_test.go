package store

import (
	"os"
	"path/filepath"
	"testing"

	"hexshell/internal/model"
)

func TestAssetLifecycle(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	list, err := s.ListAssets()
	if err != nil {
		t.Fatalf("ListAssets on empty store: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected an empty store, got %d assets", len(list))
	}

	first := model.Asset{
		ID: "id-1", Name: "prod", Host: "10.0.0.1", Port: 22, User: "root",
		AuthType: model.AuthPassword, HasSecret: true,
		CreatedAt: "2024-01-01T00:00:00Z", UpdatedAt: "2024-01-01T00:00:00Z",
	}
	if err := s.UpsertAsset(first); err != nil {
		t.Fatalf("UpsertAsset: %v", err)
	}
	got, err := s.GetAsset("id-1")
	if err != nil {
		t.Fatalf("GetAsset: %v", err)
	}
	if got.Host != "10.0.0.1" || !got.HasSecret {
		t.Fatalf("round trip mismatch: %+v", got)
	}

	first.Note = "changed"
	first.Proxy = model.ProxyConfig{Method: model.ProxySOCKS5, Host: "127.0.0.1", Port: 1080}
	if err := s.UpsertAsset(first); err != nil {
		t.Fatalf("UpsertAsset update: %v", err)
	}
	got, _ = s.GetAsset("id-1")
	if got.Note != "changed" || got.Proxy.Method != model.ProxySOCKS5 {
		t.Fatalf("nested update did not persist: %+v", got)
	}

	if err := s.TouchAsset("id-1"); err != nil {
		t.Fatalf("TouchAsset: %v", err)
	}
	if got, _ = s.GetAsset("id-1"); got.LastUsedAt == "" {
		t.Fatal("TouchAsset did not record LastUsedAt")
	}

	second := model.Asset{
		ID: "id-2", Name: "stage", Host: "10.0.0.2", Port: 2222, User: "admin",
		AuthType: model.AuthAgent, UpdatedAt: "2023-01-01T00:00:00Z",
	}
	if err := s.UpsertAsset(second); err != nil {
		t.Fatalf("UpsertAsset second: %v", err)
	}

	list, err = s.ListAssets()
	if err != nil {
		t.Fatalf("ListAssets: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 assets, got %d", len(list))
	}
	if list[0].ID != "id-1" {
		t.Fatalf("expected the recently used asset first, got %s", list[0].ID)
	}

	if err := s.DeleteAsset("id-1"); err != nil {
		t.Fatalf("DeleteAsset: %v", err)
	}
	if _, err := s.GetAsset("id-1"); err == nil {
		t.Fatal("expected ErrNotFound after delete")
	}
	if err := s.DeleteAsset("does-not-exist"); err != nil {
		t.Fatalf("deleting an unknown asset should be a no-op, got %v", err)
	}

	// The document holds hostnames and usernames, so it must not be readable
	// by other users.
	info, err := os.Stat(filepath.Join(dir, "assets.json"))
	if err != nil {
		t.Fatalf("stat assets.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected assets.json mode 0600, got %o", perm)
	}
}

func TestTunnelCRUD(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertAsset(model.Asset{ID: "a", Name: "a", UpdatedAt: "2024-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}

	created, err := s.UpsertTunnel("a", model.Tunnel{Name: "web", Type: model.TunnelLocal, BindPort: 8080, TargetHost: "10.0.0.9", TargetPort: 80})
	if err != nil {
		t.Fatalf("UpsertTunnel: %v", err)
	}
	if created.ID == "" {
		t.Fatal("expected an assigned tunnel id")
	}

	asset, _ := s.GetAsset("a")
	if len(asset.Tunnels) != 1 {
		t.Fatalf("expected 1 tunnel, got %d", len(asset.Tunnels))
	}

	created.Note = "edited"
	if _, err := s.UpsertTunnel("a", created); err != nil {
		t.Fatal(err)
	}
	asset, _ = s.GetAsset("a")
	if len(asset.Tunnels) != 1 || asset.Tunnels[0].Note != "edited" {
		t.Fatalf("tunnel update failed: %+v", asset.Tunnels)
	}

	if err := s.DeleteTunnel("a", created.ID); err != nil {
		t.Fatal(err)
	}
	asset, _ = s.GetAsset("a")
	if len(asset.Tunnels) != 0 {
		t.Fatalf("expected the tunnel to be gone, got %+v", asset.Tunnels)
	}
	if _, err := s.UpsertTunnel("missing", model.Tunnel{}); err == nil {
		t.Fatal("expected an error for an unknown asset")
	}
}

func TestHistoryAndQuickCommands(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"ls -al", "df -h", "ls /etc"} {
		if err := s.AppendHistory("a", c); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AppendHistory("b", "whoami"); err != nil {
		t.Fatal(err)
	}

	all, err := s.ListHistory("", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("expected 4 history entries, got %d", len(all))
	}
	if all[0].Command != "whoami" {
		t.Fatalf("history should be newest first, got %q", all[0].Command)
	}

	picked, err := s.ListHistory("a", "ls", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(picked) != 2 {
		t.Fatalf("expected 2 matches for asset a with filter ls, got %d", len(picked))
	}

	if err := s.ClearHistory("a"); err != nil {
		t.Fatal(err)
	}
	rest, _ := s.ListHistory("", "", 0)
	if len(rest) != 1 || rest[0].AssetID != "b" {
		t.Fatalf("scoped clear removed the wrong rows: %+v", rest)
	}

	cmd, err := s.UpsertQuickCmd(model.QuickCmd{
		Name: "tail log", Content: "tail -f {{path}}", Params: []string{"path"},
	})
	if err != nil {
		t.Fatalf("UpsertQuickCmd: %v", err)
	}
	if cmd.ID == "" || cmd.UpdatedAt == "" {
		t.Fatalf("expected id and timestamp: %+v", cmd)
	}
	if err := s.RememberParam(cmd.ID, "path", "/var/log/system.log"); err != nil {
		t.Fatal(err)
	}
	if err := s.RememberParam(cmd.ID, "path", "/var/log/system.log"); err != nil {
		t.Fatal(err)
	}
	items, _ := s.ListQuickCmds()
	if len(items) != 1 || len(items[0].ParamHistory["path"]) != 1 {
		t.Fatalf("param history should deduplicate: %+v", items)
	}
	if err := s.DeleteQuickCmd(cmd.ID); err != nil {
		t.Fatal(err)
	}
	if items, _ = s.ListQuickCmds(); len(items) != 0 {
		t.Fatalf("expected the snippet to be deleted, got %+v", items)
	}
}

func TestSyncHistoryAndSettings(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := s.AppendSync(model.SyncRecord{AssetID: "a", Name: "f", Direction: "upload"}); err != nil {
			t.Fatal(err)
		}
	}
	recs, err := s.ListSync("", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || recs[0].ID == "" || recs[0].At == "" {
		t.Fatalf("sync history not recorded properly: %+v", recs)
	}
	if err := s.ClearSync(); err != nil {
		t.Fatal(err)
	}
	if recs, _ = s.ListSync("", 0); len(recs) != 0 {
		t.Fatalf("expected cleared sync history, got %d", len(recs))
	}

	def, err := s.LoadSettings()
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if def.FontSize == 0 || def.TerminalType == "" || !def.ShowRemoteStats || def.UIFontFamily == "" || !def.EnableAnimations {
		t.Fatalf("defaults are incomplete: %+v", def)
	}
	def.FontSize = 16
	def.Theme = "light"
	def.UIFontFamily = "Test UI, sans-serif"
	def.EnableAnimations = false
	def.Categories = []string{" 生产集群 ", "生产集群", "", "测试集群"}
	def.HighlightRules = []model.HighlightRule{{ID: "r1", Pattern: "ERROR", Color: "#e06c75", Enabled: true}}
	if err := s.SaveSettings(def); err != nil {
		t.Fatal(err)
	}
	got, _ := s.LoadSettings()
	if got.FontSize != 16 || got.Theme != "light" || got.UIFontFamily != "Test UI, sans-serif" || got.EnableAnimations || len(got.HighlightRules) != 1 || len(got.Categories) != 2 || got.Categories[0] != "生产集群" {
		t.Fatalf("settings did not round trip: %+v", got)
	}
	got.Theme = "unexpected"
	if err := s.SaveSettings(got); err != nil {
		t.Fatal(err)
	}
	got, _ = s.LoadSettings()
	if got.Theme != "system" {
		t.Fatalf("invalid theme was not normalised: %q", got.Theme)
	}
}

func TestStoreSurvivesCorruptFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "assets.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := s.ListAssets(); err == nil {
		t.Fatal("expected a parse error rather than silent data loss")
	}
}

// 批量接口必须一次写盘就完成同样的增改，且行为与逐条 upsert 一致。
func TestBatchWritesMatchSingleWrites(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	seed := model.Asset{
		ID: "id-1", Name: "old", Host: "10.0.0.1", Port: 22, User: "root",
		AuthType: model.AuthPassword, CreatedAt: "2024-01-01T00:00:00Z", UpdatedAt: "2024-01-01T00:00:00Z",
	}
	if err := s.UpsertAsset(seed); err != nil {
		t.Fatalf("UpsertAsset: %v", err)
	}

	updated := seed
	updated.Name = "new"
	added := model.Asset{
		ID: "id-2", Name: "second", Host: "10.0.0.2", Port: 22, User: "admin",
		AuthType: model.AuthPrivateKey, CreatedAt: "2024-01-02T00:00:00Z", UpdatedAt: "2024-01-02T00:00:00Z",
	}
	if err := s.UpsertAssetsBatch([]model.Asset{updated, added}); err != nil {
		t.Fatalf("UpsertAssetsBatch: %v", err)
	}

	list, err := s.ListAssets()
	if err != nil {
		t.Fatalf("ListAssets: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("应有 2 个资产，实际 %d", len(list))
	}
	byID := map[string]model.Asset{}
	for _, a := range list {
		byID[a.ID] = a
	}
	if byID["id-1"].Name != "new" {
		t.Fatalf("批量更新未生效: %+v", byID["id-1"])
	}
	if byID["id-2"].Host != "10.0.0.2" {
		t.Fatalf("批量新增未生效: %+v", byID["id-2"])
	}

	recs := []model.SyncRecord{
		{ID: "r1", Name: "a.bin", Direction: "upload"},
		{Name: "b.bin", Direction: "download"}, // 缺 ID/At 由 store 补齐
	}
	if err := s.AppendSyncBatch(recs); err != nil {
		t.Fatalf("AppendSyncBatch: %v", err)
	}
	got, err := s.ListSync("", 10)
	if err != nil {
		t.Fatalf("ListSync: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("应有 2 条传输记录，实际 %d", len(got))
	}
	for _, rec := range got {
		if rec.ID == "" || rec.At == "" {
			t.Fatalf("批量写入未补齐 ID/At: %+v", rec)
		}
	}
}
