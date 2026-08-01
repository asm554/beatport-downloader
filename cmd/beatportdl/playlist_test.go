package main

import (
	"testing"

	"unspok3n/beatportdl/internal/beatport"
)

func TestParseTrackListLine(t *testing.T) {
	entry, ok := parseTrackListLine("[04:45](https://example.test/watch?t=285) David Mackay - Rendezvous")
	if !ok {
		t.Fatal("expected line to be parsed")
	}
	if entry.Artist != "David Mackay" || entry.Title != "Rendezvous" {
		t.Fatalf("unexpected entry: %#v", entry)
	}

	entry, ok = parseTrackListLine("Chris Luno – Dolphin Groove")
	if !ok || entry.Artist != "Chris Luno" || entry.Title != "Dolphin Groove" {
		t.Fatalf("unexpected en-dash entry: %#v, %v", entry, ok)
	}
}

func TestScoreTrackPrefersMatchingArtistAndMix(t *testing.T) {
	entry := trackListEntry{Artist: "Samm, Ajna", Title: "Move (Maz Remix)"}
	track := beatport.Track{
		Name:    beatport.SanitizedString("Move"),
		MixName: beatport.SanitizedString("Maz Remix"),
		Artists: beatport.Artists{{Name: "Samm"}, {Name: "Ajna"}},
	}
	if got := scoreTrack(entry, track); got < 110 {
		t.Fatalf("scoreTrack() = %d; want a high-confidence match", got)
	}
}

func TestHasArtistMatchRejectsSameTitleByWrongArtist(t *testing.T) {
	entry := trackListEntry{Artist: "David Mackay", Title: "Rendezvous"}
	wrong := beatport.Track{Name: beatport.SanitizedString("Rendezvous"), Artists: beatport.Artists{{Name: "PAWSA"}}}
	right := beatport.Track{Name: beatport.SanitizedString("Rendezvous"), Artists: beatport.Artists{{Name: "David Mackay"}}}
	if hasArtistMatch(entry, wrong) {
		t.Fatal("wrong artist must not match")
	}
	if !hasArtistMatch(entry, right) {
		t.Fatal("expected exact artist to match")
	}
}

func TestHasArtistMatchAcceptsBeatportCountrySuffix(t *testing.T) {
	entry := trackListEntry{Artist: "Samm, Ajna", Title: "Move (Maz Remix)"}
	track := beatport.Track{Artists: beatport.Artists{{Name: "Ajna (BE)"}, {Name: "Samm (BE)"}}}
	if !hasArtistMatch(entry, track) {
		t.Fatal("Beatport country suffix should not prevent an artist match")
	}
}

func TestMixPreferenceWithoutRequestedRemix(t *testing.T) {
	entry := trackListEntry{Artist: "Chris Luno", Title: "Dolphin Groove"}
	base := beatport.Track{Name: beatport.SanitizedString("Dolphin Groove"), Artists: beatport.Artists{{Name: "Chris Luno"}}}
	extended := base
	extended.MixName = beatport.SanitizedString("Extended Mix")
	original := base
	original.MixName = beatport.SanitizedString("Original Mix")
	remix := base
	remix.MixName = beatport.SanitizedString("Random Remix")

	if scoreTrack(entry, extended) <= scoreTrack(entry, original) {
		t.Fatal("Extended Mix should rank above Original Mix")
	}
	if scoreTrack(entry, original) <= scoreTrack(entry, remix) {
		t.Fatal("Original Mix should rank above an unspecified remix")
	}
	if !isAutomaticMixChoice(entry, extended) || isAutomaticMixChoice(entry, remix) {
		t.Fatal("only original/extended versions should be selected automatically")
	}
}

func TestRankedTracksDeduplicatesIdenticalVersions(t *testing.T) {
	entry := trackListEntry{Artist: "Jitwam", Title: "Morning Coffee"}
	track1 := beatport.Track{ID: 1, Name: beatport.SanitizedString("Morning Coffee"), MixName: beatport.SanitizedString("Extended Mix"), Artists: beatport.Artists{{Name: "Jitwam"}}}
	track2 := track1
	track2.ID = 2
	if got := len(rankedTracks(entry, []beatport.Track{track1, track2})); got != 1 {
		t.Fatalf("rankedTracks() returned %d duplicate versions; want 1", got)
	}
}

func TestUnavailableEntry(t *testing.T) {
	for _, title := range []string{"ID", "Baby Don't Stop (unveröffentlicht)"} {
		if !unavailableEntry(trackListEntry{Title: title}) {
			t.Fatalf("%q should be unavailable", title)
		}
	}
}

func TestNormalizeInputPath(t *testing.T) {
	got := normalizeInputPath(`'/Users/test/ChrisLuno\ Trackliste.txt' `)
	want := "/Users/test/ChrisLuno Trackliste.txt"
	if got != want {
		t.Fatalf("normalizeInputPath() = %q; want %q", got, want)
	}
}
