package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestDatedDownloadsDirectoryReplacesExistingDate(t *testing.T) {
	now := time.Date(2026, time.August, 2, 12, 0, 0, 0, time.Local)
	got := datedDownloadsDirectory(filepath.Join("Music", "Beatport Downloads", "2026-07-30"), now)
	want := filepath.Join("Music", "Beatport Downloads", "2026-08-02")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDatedDownloadsDirectoryAppendsDateToBase(t *testing.T) {
	now := time.Date(2026, time.August, 2, 12, 0, 0, 0, time.Local)
	got := datedDownloadsDirectory(filepath.Join("Music", "Beatport Downloads"), now)
	want := filepath.Join("Music", "Beatport Downloads", "2026-08-02")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
