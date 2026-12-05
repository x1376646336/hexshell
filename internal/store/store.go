// Package store persists the app's local state as small JSON documents:
// connection profiles, quick commands, command history, file-sync history and
// settings. It never stores secrets; see package secret for those.
package store

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"hexshell/internal/model"
)

// ErrNotFound is returned when an ID does not exist.
var ErrNotFound = errors.New("not found")

// Store is a concurrency-safe, JSON-backed data store.
type Store struct {
	dir string
	mu  sync.Mutex
}

// New prepares the store inside dir.
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	return &Store{dir: dir}, nil
}

// Dir reports the backing directory.
func (s *Store) Dir() string { return s.dir }

// Path reports a named document's location, for display in the UI.
func (s *Store) Path(name string) string { return filepath.Join(s.dir, name+".json") }

// AssetsPath is the connection document, shown in the sidebar.
func (s *Store) AssetsPath() string { return s.Path("assets") }

func (s *Store) read(name string, out any) error {
	raw, err := os.ReadFile(s.Path(name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("parse %s: %w", s.Path(name), err)
	}
	return nil
}

func (s *Store) write(name string, in any) error {
	raw, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, name+"-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.Path(name))
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// ---------- assets ----------

type assetDoc struct {
	Version int           `json:"version"`
	Assets  []model.Asset `json:"assets"`
}

func (s *Store) loadAssets() (assetDoc, error) {
	doc := assetDoc{Version: 1}
	err := s.read("assets", &doc)
	return doc, err
}

// ListAssets returns every asset, most recently used first.
func (s *Store) ListAssets() ([]model.Asset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadAssets()
	if err != nil {
		return nil, err
	}
	assets := doc.Assets
	if assets == nil {
		assets = []model.Asset{}
	}
	sort.SliceStable(assets, func(i, j int) bool { return rank(assets[i]) > rank(assets[j]) })
	return assets, nil
}

func rank(a model.Asset) string {
	if a.LastUsedAt != "" {
		return a.LastUsedAt
	}
	return a.UpdatedAt
}

// GetAsset returns one asset.
func (s *Store) GetAsset(id string) (model.Asset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getAssetLocked(id)
}

func (s *Store) getAssetLocked(id string) (model.Asset, error) {
	doc, err := s.loadAssets()
	if err != nil {
		return model.Asset{}, err
	}
	for _, a := range doc.Assets {
		if a.ID == id {
			return a, nil
		}
	}
	return model.Asset{}, ErrNotFound
}

// UpsertAsset inserts or replaces an asset by ID.
func (s *Store) UpsertAsset(asset model.Asset) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validateTunnelBindings(asset.Tunnels); err != nil {
		return err
	}
	return s.upsertAssetLocked(asset)
}

func (s *Store) upsertAssetLocked(asset model.Asset) error {
	doc, err := s.loadAssets()
	if err != nil {
		return err
	}
	for i, a := range doc.Assets {
		if a.ID == asset.ID {
			doc.Assets[i] = asset
			return s.write("assets", doc)
		}
	}
	doc.Assets = append(doc.Assets, asset)
	return s.write("assets", doc)
}

// UpsertAssetsBatch adds or replaces several assets in one document update.
// Batch import and batch edit would otherwise rewrite the whole assets file
// once per asset.
func (s *Store) UpsertAssetsBatch(assets []model.Asset) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadAssets()
	if err != nil {
		return err
	}
	for _, asset := range assets {
		if err := validateTunnelBindings(asset.Tunnels); err != nil {
			return err
		}
		replaced := false
		for i, a := range doc.Assets {
			if a.ID == asset.ID {
				doc.Assets[i] = asset
				replaced = true
				break
			}
		}
		if !replaced {
			doc.Assets = append(doc.Assets, asset)
		}
	}
	return s.write("assets", doc)
}

// DeleteAsset removes an asset. Deleting an unknown ID is not an error.
func (s *Store) DeleteAsset(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadAssets()
	if err != nil {
		return err
	}
	kept := make([]model.Asset, 0, len(doc.Assets))
	for _, a := range doc.Assets {
		if a.ID != id {
			kept = append(kept, a)
		}
	}
	doc.Assets = kept
	return s.write("assets", doc)
}

// TouchAsset records a successful connection.
func (s *Store) TouchAsset(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	asset, err := s.getAssetLocked(id)
	if err != nil {
		return err
	}
	asset.LastUsedAt = now()
	return s.upsertAssetLocked(asset)
}

// A local TCP forward and a local SOCKS proxy share the same listener namespace.
// Remote listeners live on the server, separately from local listeners.
func tunnelBindingConflicts(a, b model.Tunnel) bool {
	remote := func(t model.Tunnel) bool { return t.Type == model.TunnelRemote || t.Type == model.TunnelRemoteSOCKS5 }
	ip := func(value string) string {
		value = strings.TrimSpace(value)
		if value == "" {
			return "127.0.0.1"
		}
		return strings.ToLower(value)
	}
	if a.BindPort != b.BindPort || remote(a) != remote(b) {
		return false
	}
	x, y := ip(a.BindIP), ip(b.BindIP)
	return x == y || x == "0.0.0.0" || y == "0.0.0.0" || x == "::" || y == "::"
}

func validateTunnelBindings(tunnels []model.Tunnel) error {
	for i, t := range tunnels {
		for _, existing := range tunnels[:i] {
			if t.ID != "" && t.ID == existing.ID || tunnelBindingConflicts(t, existing) {
				return fmt.Errorf("端口 %d 已有转发规则，请编辑已有规则，不要重复创建", t.BindPort)
			}
		}
	}
	return nil
}

// UpsertTunnel adds or replaces one tunnel rule on an asset.
func (s *Store) UpsertTunnel(assetID string, tunnel model.Tunnel) (model.Tunnel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	asset, err := s.getAssetLocked(assetID)
	if err != nil {
		return model.Tunnel{}, err
	}
	for _, existing := range asset.Tunnels {
		if (tunnel.ID == "" || existing.ID != tunnel.ID) && tunnelBindingConflicts(existing, tunnel) {
			return model.Tunnel{}, fmt.Errorf("端口 %d 已有转发规则，请编辑已有规则，不要重复创建", tunnel.BindPort)
		}
	}
	if tunnel.ID == "" {
		id, err := newID()
		if err != nil {
			return model.Tunnel{}, err
		}
		tunnel.ID = id
	}
	replaced := false
	for i := range asset.Tunnels {
		if asset.Tunnels[i].ID == tunnel.ID {
			asset.Tunnels[i] = tunnel
			replaced = true
			break
		}
	}
	if !replaced {
		asset.Tunnels = append(asset.Tunnels, tunnel)
	}
	asset.UpdatedAt = now()
	if err := s.upsertAssetLocked(asset); err != nil {
		return model.Tunnel{}, err
	}
	return tunnel, nil
}

// DeleteTunnel removes one tunnel rule from an asset.
func (s *Store) DeleteTunnel(assetID, tunnelID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	asset, err := s.getAssetLocked(assetID)
	if err != nil {
		return err
	}
	kept := make([]model.Tunnel, 0, len(asset.Tunnels))
	for _, t := range asset.Tunnels {
		if t.ID != tunnelID {
			kept = append(kept, t)
		}
	}
	asset.Tunnels = kept
	asset.UpdatedAt = now()
	return s.upsertAssetLocked(asset)
}

// ---------- quick commands ----------

type quickDoc struct {
	Version int              `json:"version"`
	Items   []model.QuickCmd `json:"items"`
}

// ListQuickCmds returns saved snippets, newest first.
func (s *Store) ListQuickCmds() ([]model.QuickCmd, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := quickDoc{Version: 1}
	if err := s.read("quickcmds", &doc); err != nil {
		return nil, err
	}
	items := doc.Items
	if items == nil {
		items = []model.QuickCmd{}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].UpdatedAt > items[j].UpdatedAt })
	return items, nil
}

// UpsertQuickCmd inserts or replaces a snippet.
func (s *Store) UpsertQuickCmd(cmd model.QuickCmd) (model.QuickCmd, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := quickDoc{Version: 1}
	if err := s.read("quickcmds", &doc); err != nil {
		return model.QuickCmd{}, err
	}
	if cmd.ID == "" {
		id, err := newID()
		if err != nil {
			return model.QuickCmd{}, err
		}
		cmd.ID = id
	}
	cmd.UpdatedAt = now()
	found := false
	for i := range doc.Items {
		if doc.Items[i].ID == cmd.ID {
			doc.Items[i] = cmd
			found = true
			break
		}
	}
	if !found {
		doc.Items = append(doc.Items, cmd)
	}
	if err := s.write("quickcmds", doc); err != nil {
		return model.QuickCmd{}, err
	}
	return cmd, nil
}

// DeleteQuickCmd removes a snippet.
func (s *Store) DeleteQuickCmd(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := quickDoc{Version: 1}
	if err := s.read("quickcmds", &doc); err != nil {
		return err
	}
	kept := make([]model.QuickCmd, 0, len(doc.Items))
	for _, c := range doc.Items {
		if c.ID != id {
			kept = append(kept, c)
		}
	}
	doc.Items = kept
	return s.write("quickcmds", doc)
}

// RememberParam values are appended to a snippet's per-parameter history.
func (s *Store) RememberParam(cmdID, param, value string) error {
	if value == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := quickDoc{Version: 1}
	if err := s.read("quickcmds", &doc); err != nil {
		return err
	}
	for i := range doc.Items {
		if doc.Items[i].ID != cmdID {
			continue
		}
		if doc.Items[i].ParamHistory == nil {
			doc.Items[i].ParamHistory = map[string][]string{}
		}
		existing := doc.Items[i].ParamHistory[param]
		for _, v := range existing {
			if v == value {
				return nil
			}
		}
		existing = append([]string{value}, existing...)
		if len(existing) > 20 {
			existing = existing[:20]
		}
		doc.Items[i].ParamHistory[param] = existing
		return s.write("quickcmds", doc)
	}
	return ErrNotFound
}

// ---------- command history ----------

type historyDoc struct {
	Version int                  `json:"version"`
	Items   []model.HistoryEntry `json:"items"`
}

const historyLimit = 5000

// AppendHistory records one executed command.
func (s *Store) AppendHistory(assetID, command string) error {
	if command == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := historyDoc{Version: 1}
	if err := s.read("history", &doc); err != nil {
		return err
	}
	id, err := newID()
	if err != nil {
		return err
	}
	doc.Items = append(doc.Items, model.HistoryEntry{
		ID: id, AssetID: assetID, Command: command, At: now(),
	})
	if len(doc.Items) > historyLimit {
		doc.Items = doc.Items[len(doc.Items)-historyLimit:]
	}
	return s.write("history", doc)
}

// ListHistory returns history newest first, optionally filtered by asset and a
// case-insensitive substring.
func (s *Store) ListHistory(assetID, filter string, limit int) ([]model.HistoryEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := historyDoc{Version: 1}
	if err := s.read("history", &doc); err != nil {
		return nil, err
	}
	out := make([]model.HistoryEntry, 0, len(doc.Items))
	needle := lower(filter)
	for i := len(doc.Items) - 1; i >= 0; i-- {
		it := doc.Items[i]
		if assetID != "" && it.AssetID != assetID {
			continue
		}
		if needle != "" && !contains(lower(it.Command), needle) {
			continue
		}
		out = append(out, it)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// ClearHistory removes history, optionally for a single asset only.
func (s *Store) ClearHistory(assetID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if assetID == "" {
		return s.write("history", historyDoc{Version: 1})
	}
	doc := historyDoc{Version: 1}
	if err := s.read("history", &doc); err != nil {
		return err
	}
	kept := make([]model.HistoryEntry, 0, len(doc.Items))
	for _, it := range doc.Items {
		if it.AssetID != assetID {
			kept = append(kept, it)
		}
	}
	doc.Items = kept
	return s.write("history", doc)
}

// ---------- file sync history ----------

type syncDoc struct {
	Version int                `json:"version"`
	Items   []model.SyncRecord `json:"items"`
}

const syncLimit = 2000

// AppendSync records a completed (or failed) transfer.
func (s *Store) AppendSync(rec model.SyncRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := syncDoc{Version: 1}
	if err := s.read("synchistory", &doc); err != nil {
		return err
	}
	if rec.ID == "" {
		id, err := newID()
		if err != nil {
			return err
		}
		rec.ID = id
	}
	if rec.At == "" {
		rec.At = now()
	}
	doc.Items = append(doc.Items, rec)
	if len(doc.Items) > syncLimit {
		doc.Items = doc.Items[len(doc.Items)-syncLimit:]
	}
	return s.write("synchistory", doc)
}

// AppendSyncBatch records several transfers with one document update; a batch
// upload would otherwise rewrite the whole history file once per file.
func (s *Store) AppendSyncBatch(recs []model.SyncRecord) error {
	if len(recs) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := syncDoc{Version: 1}
	if err := s.read("synchistory", &doc); err != nil {
		return err
	}
	for _, rec := range recs {
		if rec.ID == "" {
			id, err := newID()
			if err != nil {
				return err
			}
			rec.ID = id
		}
		if rec.At == "" {
			rec.At = now()
		}
		doc.Items = append(doc.Items, rec)
	}
	if len(doc.Items) > syncLimit {
		doc.Items = doc.Items[len(doc.Items)-syncLimit:]
	}
	return s.write("synchistory", doc)
}

// ListSync returns transfer history newest first.
func (s *Store) ListSync(assetID string, limit int) ([]model.SyncRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := syncDoc{Version: 1}
	if err := s.read("synchistory", &doc); err != nil {
		return nil, err
	}
	out := make([]model.SyncRecord, 0, len(doc.Items))
	for i := len(doc.Items) - 1; i >= 0; i-- {
		if assetID != "" && doc.Items[i].AssetID != assetID {
			continue
		}
		out = append(out, doc.Items[i])
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// ClearSync removes transfer history.
func (s *Store) ClearSync() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write("synchistory", syncDoc{Version: 1})
}

// ---------- settings ----------

// LoadSettings returns settings, falling back to defaults.
func (s *Store) LoadSettings() (model.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := DefaultSettings()
	if err := s.read("settings", &st); err != nil {
		return DefaultSettings(), err
	}
	if st.SFTPLocalDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			st.SFTPLocalDir = filepath.Join(home, "Downloads")
		}
	}
	return st, nil
}

// SaveSettings persists settings.
func (s *Store) SaveSettings(st model.Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.Theme = cleanTheme(st.Theme)
	st.UIFontFamily = strings.TrimSpace(st.UIFontFamily)
	if st.UIFontFamily == "" {
		st.UIFontFamily = defaultUIFontFamily
	}
	st.Categories = cleanCategories(st.Categories)
	return s.write("settings", st)
}

func cleanTheme(theme string) string {
	switch theme {
	case "light", "dark":
		return theme
	default:
		return "system"
	}
}

func cleanCategories(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		name := strings.TrimSpace(raw)
		key := strings.ToLower(name)
		if name == "" {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, name)
	}
	return out
}

// DefaultSettings is the configuration used before anything is saved.
const defaultUIFontFamily = "-apple-system, BlinkMacSystemFont, 'Helvetica Neue', 'PingFang SC', 'Microsoft YaHei', sans-serif"

func DefaultSettings() model.Settings {
	home, _ := os.UserHomeDir()
	return model.Settings{
		Theme:                 "system",
		UIFontFamily:          defaultUIFontFamily,
		EnableAnimations:      true,
		FontFamily:            "Menlo, Monaco, monospace",
		FontSize:              13,
		LineHeight:            1.25,
		Scrollback:            10000,
		CursorBlink:           true,
		CursorStyle:           "block",
		ShowRemoteStats:       true,
		ConfirmMultiLinePaste: true,
		ConfirmCloseTab:       true,
		LogDir:                filepath.Join(home, "Documents", "hexshell-logs"),
		SFTPLocalDir:          filepath.Join(home, "Downloads"),
		SFTPPanelWidth:        440,
		Heartbeat:             30,
		Timeout:               12,
		TerminalType:          "xterm-256color",
		Charset:               "auto",
		HighlightRules:        []model.HighlightRule{},
	}
}

func lower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

func contains(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	const hex = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = hex[v>>4]
		out[i*2+1] = hex[v&0x0f]
	}
	return string(out), nil
}
