package tracklist

import "testing"

func parseAll(t *testing.T, lines []string) []Entry {
	t.Helper()
	entries := make([]Entry, 0, len(lines))
	for _, line := range lines {
		entry, ok := ParseLine(line)
		if !ok {
			t.Fatalf("line not parsed: %q", line)
		}
		entries = append(entries, entry)
	}
	return entries
}

// Taken from the description of youtube.com/watch?v=5owuppOYgZ8, which lists
// its tracks as "Title - Artist".
var invertedList = []string{
	"Teardrops (Rules Extended Mix) - Womack & Womack, Rules",
	"Faith in the Footsteps - Rioleval",
	"Get 2 Know Me - Ashibah",
	"Nothing Wrong (Extended Love Mix) - OMRI.",
	"Untouchable (Extended) - Mita Gami, Garden City Movement",
	"Bloom - Franky Rizardo",
	"Straight from the Underground - Løne Døg",
	"Sex & The City (MK Remix) - HoneyLuv, Seth Troxler, Paul Johnson, MK",
	"Outrun (Original Club Mix) - Jeremy Olander, Fahlberg",
	"Flowerhead (2016 Rework) - La Fleur",
	"And 1 (Extended Mix) - Mele",
	"Yo Yo Get Funky (Andre Zimmer Remix) - Fast Eddie, Andre Zimmer",
}

var conventionalList = []string{
	"Womack & Womack, Rules - Teardrops (Rules Extended Mix)",
	"Rioleval - Faith in the Footsteps",
	"OMRI. - Nothing Wrong (Extended Love Mix)",
	"Mita Gami, Garden City Movement - Untouchable (Extended)",
	"Franky Rizardo - Bloom",
	"Mele - And 1 (Extended Mix)",
}

func TestDetectOrientationInverted(t *testing.T) {
	entries := parseAll(t, invertedList)
	if got := DetectOrientation(entries); got != TitleArtist {
		t.Fatalf("DetectOrientation() = %v; want %v", got, TitleArtist)
	}

	applied := Apply(entries, TitleArtist)
	if applied[0].Artist != "Womack & Womack, Rules" {
		t.Fatalf("artist = %q; want %q", applied[0].Artist, "Womack & Womack, Rules")
	}
	if applied[0].Title != "Teardrops (Rules Extended Mix)" {
		t.Fatalf("title = %q; want %q", applied[0].Title, "Teardrops (Rules Extended Mix)")
	}
	// Lines without a version marker have to follow the detected orientation
	// too, otherwise half the list stays inverted.
	if applied[1].Artist != "Rioleval" || applied[1].Title != "Faith in the Footsteps" {
		t.Fatalf("unmarked line not swapped: %#v", applied[1])
	}
	if applied[0].Original != invertedList[0] {
		t.Fatalf("Original must survive the swap, got %q", applied[0].Original)
	}
}

func TestDetectOrientationConventional(t *testing.T) {
	entries := parseAll(t, conventionalList)
	if got := DetectOrientation(entries); got != ArtistTitle {
		t.Fatalf("DetectOrientation() = %v; want %v", got, ArtistTitle)
	}
	applied := Apply(entries, ArtistTitle)
	if applied[0].Artist != "Womack & Womack, Rules" || applied[0].Title != "Teardrops (Rules Extended Mix)" {
		t.Fatalf("conventional entry must stay untouched: %#v", applied[0])
	}
}

func TestDetectOrientationDefaultsToConventional(t *testing.T) {
	// No version markers anywhere means no signal; the conventional layout
	// has to win so behaviour does not change for plain lists.
	entries := parseAll(t, []string{
		"Chris Luno - Dolphin Groove",
		"Jitwam - Morning Coffee",
		"Ashibah - Get 2 Know Me",
	})
	if got := DetectOrientation(entries); got != ArtistTitle {
		t.Fatalf("DetectOrientation() = %v; want %v", got, ArtistTitle)
	}
}

func TestDetectOrientationIgnoresSingleWeakSignal(t *testing.T) {
	// One inverted-looking line among many is not enough to flip the whole
	// list; the per-entry fallback handles those individually.
	entries := parseAll(t, []string{
		"Chris Luno - Dolphin Groove",
		"Jitwam - Morning Coffee",
		"Move (Maz Remix) - Samm, Ajna",
	})
	if got := DetectOrientation(entries); got != ArtistTitle {
		t.Fatalf("DetectOrientation() = %v; want %v", got, ArtistTitle)
	}
}

func TestParseLine(t *testing.T) {
	entry, ok := ParseLine("[04:45](https://example.test/watch?t=285) David Mackay - Rendezvous")
	if !ok || entry.Artist != "David Mackay" || entry.Title != "Rendezvous" {
		t.Fatalf("unexpected entry: %#v, ok=%v", entry, ok)
	}

	entry, ok = ParseLine("Chris Luno – Dolphin Groove")
	if !ok || entry.Artist != "Chris Luno" || entry.Title != "Dolphin Groove" {
		t.Fatalf("unexpected en-dash entry: %#v, ok=%v", entry, ok)
	}

	// The non-greedy first group has to split on the first separator so that
	// remix credits inside the title survive.
	entry, ok = ParseLine("Womack & Womack - Teardrops - Rules Extended Mix")
	if !ok || entry.Artist != "Womack & Womack" || entry.Title != "Teardrops - Rules Extended Mix" {
		t.Fatalf("unexpected multi-dash entry: %#v, ok=%v", entry, ok)
	}

	if _, ok := ParseLine("   "); ok {
		t.Fatal("blank line must not parse")
	}
	if _, ok := ParseLine("TRACKLIST:"); ok {
		t.Fatal("line without separator must not parse")
	}
}

func TestParseCopiedYouTubeTracklistOnOneLine(t *testing.T) {
	text := `[[00:21](https://www.youtube.com/watch?v=x\&t=21s)] Armand Van Helden - NYC Beats (Soul Mass Transit System Edit) [[06:07](https://www.youtube.com/watch?v=x\&t=367s)] Waifs & Strays - Body Shiver (Hot Natured Remix) [HOT CREATIONS] [[1:01:57](https://www.youtube.com/watch?v=x\&t=3717s)] Jesse Maas - Ltd`
	entries := ParseText(text)
	if len(entries) != 3 {
		t.Fatalf("ParseText() returned %d entries; want 3: %#v", len(entries), entries)
	}
	if entries[0].Artist != "Armand Van Helden" || entries[0].Title != "NYC Beats (Soul Mass Transit System Edit)" {
		t.Fatalf("unexpected first entry: %#v", entries[0])
	}
	if entries[1].Title != "Body Shiver (Hot Natured Remix)" {
		t.Fatalf("label was not removed: %#v", entries[1])
	}
}

func TestParseTwoTracksAtSameTimestamp(t *testing.T) {
	text := `[[1:43:20](https://www.youtube.com/watch?v=x\&t=6200s)] Midland - Final Credits [REGRADED] + Lee Alfred - Rockin’ Poppin’ Full Tilting [CANCER RECORDS]`
	entries := ParseText(text)
	if len(entries) != 2 {
		t.Fatalf("ParseText() returned %d entries; want 2: %#v", len(entries), entries)
	}
	if entries[0].Artist != "Midland" || entries[0].Title != "Final Credits" {
		t.Fatalf("unexpected first entry: %#v", entries[0])
	}
	if entries[1].Artist != "Lee Alfred" || entries[1].Title != "Rockin’ Poppin’ Full Tilting" {
		t.Fatalf("unexpected second entry: %#v", entries[1])
	}
}

func TestHasVersionMarker(t *testing.T) {
	marked := []string{
		"Teardrops (Rules Extended Mix)",
		"Untouchable (Extended)",
		"Flowerhead (2016 Rework)",
		"Something [Radio Edit]",
		"Outrun (Original Club Mix)",
	}
	for _, value := range marked {
		if !HasVersionMarker(value) {
			t.Errorf("HasVersionMarker(%q) = false; want true", value)
		}
	}

	unmarked := []string{
		"Womack & Womack, Rules",
		"Murphy's Law (UK)",
		"Qobra (IT)",
		"Faith in the Footsteps",
		"OMRI.",
	}
	for _, value := range unmarked {
		if HasVersionMarker(value) {
			t.Errorf("HasVersionMarker(%q) = true; want false", value)
		}
	}
}

func TestSwap(t *testing.T) {
	entry := Entry{Original: "a - b", Artist: "a", Title: "b"}
	got := Swap(entry)
	if got.Artist != "b" || got.Title != "a" || got.Original != "a - b" {
		t.Fatalf("Swap() = %#v", got)
	}
}
