package sshx

import "testing"

func TestRemoteTailWindow(t *testing.T) {
	tests := []struct {
		name                string
		size, offset, limit int64
		start               int64
		reset, truncated    bool
	}{
		{name: "first small read", size: 30, offset: -1, limit: 100, start: 0},
		{name: "first large read", size: 300, offset: -1, limit: 100, start: 200, truncated: true},
		{name: "incremental read", size: 130, offset: 100, limit: 100, start: 100},
		{name: "fell behind", size: 400, offset: 100, limit: 100, start: 300, truncated: true},
		{name: "file truncated", size: 20, offset: 100, limit: 100, start: 0, reset: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, reset, truncated := remoteTailWindow(tt.size, tt.offset, tt.limit)
			if start != tt.start || reset != tt.reset || truncated != tt.truncated {
				t.Fatalf("got (%d, %v, %v), want (%d, %v, %v)", start, reset, truncated, tt.start, tt.reset, tt.truncated)
			}
		})
	}
}
