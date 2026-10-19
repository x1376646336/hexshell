package sshx

import (
	"strings"
	"testing"
)

func TestDetectArchiveFormat(t *testing.T) {
	cases := []struct {
		name   string
		kind   archiveKind
		single bool
	}{
		{"release.ZIP", archiveZip, false},
		{"backup.tar", archiveTar, false},
		{"backup.tar.gz", archiveTarGz, false},
		{"backup.tgz", archiveTarGz, false},
		{"backup.tar.bz2", archiveTarBz2, false},
		{"backup.tbz2", archiveTarBz2, false},
		{"backup.tar.xz", archiveTarXz, false},
		{"backup.txz", archiveTarXz, false},
		{"backup.tar.zst", archiveTarZst, false},
		{"backup.tzst", archiveTarZst, false},
		{"bundle.7z", archive7z, false},
		{"bundle.rar", archiveRar, false},
		{"database.sql.gz", archiveGz, true},
		{"database.sql.bz2", archiveBz2, true},
		{"database.sql.xz", archiveXz, true},
		{"database.sql.zst", archiveZst, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := detectArchiveFormat(tc.name)
			if err != nil {
				t.Fatalf("detectArchiveFormat: %v", err)
			}
			if got.kind != tc.kind || got.single != tc.single {
				t.Fatalf("got kind=%q single=%v, want kind=%q single=%v", got.kind, got.single, tc.kind, tc.single)
			}
		})
	}
	for _, name := range []string{"notes.txt", "empty.gz.gz.tmp", ".gz", "directory"} {
		if _, err := detectArchiveFormat(name); err == nil {
			t.Fatalf("%q should be rejected", name)
		}
	}
}

func TestArchiveExtractCommandQuotesPathsAndSelectsTools(t *testing.T) {
	archive := "/tmp/release's files.zip"
	target := "/srv/app's next"
	format, err := detectArchiveFormat(archive)
	if err != nil {
		t.Fatal(err)
	}
	command := archiveExtractCommand(format, archive, target, false)
	for _, want := range []string{"command -v unzip", shellQuote(archive), shellQuote("-o" + target), "-aos"} {
		if !strings.Contains(command, want) {
			t.Fatalf("command missing %q: %s", want, command)
		}
	}
	if strings.Contains(command, " -o "+target+" ") {
		t.Fatalf("target path was inserted without quoting: %s", command)
	}
	if strings.Contains(command, "unzip -q") || strings.Contains(command, shellQuote(archive)+" >/dev/null") || !strings.Contains(command, "-bb1") {
		t.Fatalf("command must preserve per-file progress output: %s", command)
	}
}

func TestArchiveExtractCommandsEnableVerboseProgress(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"backup.tar", "tar -xvf"},
		{"backup.tar.gz", "tar -xzvf"},
		{"backup.tar.bz2", "tar -xjvf"},
		{"backup.tar.xz", "tar -xJvf"},
		{"bundle.7z", "-bb1"},
		{"bundle.rar", "-idp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			format, err := detectArchiveFormat(tc.name)
			if err != nil {
				t.Fatal(err)
			}
			command := archiveExtractCommand(format, "/tmp/"+tc.name, "/tmp/output", true)
			if !strings.Contains(command, tc.want) {
				t.Fatalf("command missing %q: %s", tc.want, command)
			}
		})
	}
}

func TestExtractEntryFromLine(t *testing.T) {
	target := "/srv/release"
	cases := []struct {
		line string
		want string
		ok   bool
	}{
		{"  inflating: /srv/release/bin/java", "/srv/release/bin/java", true},
		{" extracting: /srv/release/conf/app.yml", "/srv/release/conf/app.yml", true},
		{"bin/server", "/srv/release/bin/server", true},
		{"- lib/runtime.jar", "/srv/release/lib/runtime.jar", true},
		{"Extracting  /srv/release/readme.txt                  OK", "/srv/release/readme.txt", true},
		{"Archive:  release.zip", "", false},
		{"7-Zip 24.09 (x64)", "", false},
		{"1 file, 1024 bytes", "", false},
		{" 42% 128 - lib/runtime.jar", "", false},
		{"Everything is Ok", "", false},
	}
	for _, tc := range cases {
		got, ok := extractEntryFromLine(tc.line, target)
		if ok != tc.ok || got != tc.want {
			t.Errorf("extractEntryFromLine(%q) = %q, %v; want %q, %v", tc.line, got, ok, tc.want, tc.ok)
		}
	}
}

func TestLastInteger(t *testing.T) {
	for input, want := range map[string]int{
		"125\n":                    125,
		"find: warning\n42\n":      42,
		"no usable count returned": 0,
	} {
		if got := lastInteger(input); got != want {
			t.Errorf("lastInteger(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestSingleStreamCommandProtectsExistingTarget(t *testing.T) {
	format, err := detectArchiveFormat("database.sql.gz")
	if err != nil {
		t.Fatal(err)
	}
	protected := archiveExtractCommand(format, "/tmp/database.sql.gz", "/tmp/database.sql", false)
	if !strings.Contains(protected, "if [ -e ") || !strings.Contains(protected, "gzip -dc") {
		t.Fatalf("non-overwrite command is not protected: %s", protected)
	}
	overwrite := archiveExtractCommand(format, "/tmp/database.sql.gz", "/tmp/database.sql", true)
	if strings.Contains(overwrite, "if [ -e ") {
		t.Fatalf("overwrite command should not reject an existing file: %s", overwrite)
	}
}
