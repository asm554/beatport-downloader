// Package tracklist parses "Artist - Title" style track lists and works out
// which side of the separator holds the artist. YouTube DJ sets are
// inconsistent here: some describe tracks as "Artist - Title", others as
// "Title - Artist", and guessing wrong makes every artist comparison fail.
package tracklist

import (
	"regexp"
	"strings"
)

// Entry is a single parsed track list line. Artist and Title are assigned
// after the orientation of the list has been resolved.
type Entry struct {
	Original string
	Artist   string
	Title    string
}

// Orientation describes on which side of the separator the artist is listed.
type Orientation int

const (
	// ArtistTitle is the conventional "Artist - Title" layout.
	ArtistTitle Orientation = iota
	// TitleArtist is the inverted "Title - Artist" layout.
	TitleArtist
)

func (o Orientation) String() string {
	if o == TitleArtist {
		return "Titel - Artist"
	}
	return "Artist - Titel"
}

var lineRE = regexp.MustCompile(`^\s*(?:\[?\[[^]]+\]\([^)]+\)\]?\s*)?(.+?)\s+[\-–—]\s+(.+?)\s*$`)
var timestampLinkRE = regexp.MustCompile(`\[?\[\d{1,2}:\d{2}(?::\d{2})?\]\([^)]+\)\]?`)
var trailingBracketRE = regexp.MustCompile(`\s*\[([^][]+)\]\s*$`)

// versionMarkerRE matches a parenthesised or bracketed mix version such as
// "(Extended Mix)", "(Maz Remix)" or "[Radio Edit]". These only ever belong to
// a track title, never to an artist name, which makes them a reliable signal
// for telling the two sides apart.
var versionMarkerRE = regexp.MustCompile(
	`(?i)[\(\[][^()\[\]]*\b(?:mix|remix|edit|dub|version|rework|remaster|bootleg|vip|instrumental|reprise|interlude|extended|original|acapella|acappella)\b[^()\[\]]*[\)\]]`,
)

// ParseLine splits a single line into its two sides. The first side is stored
// as Artist, which is only correct for ArtistTitle lists; call
// DetectOrientation over all entries and then Apply to fix the assignment.
func ParseLine(line string) (Entry, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return Entry{}, false
	}
	matches := lineRE.FindStringSubmatch(line)
	if len(matches) != 3 {
		return Entry{}, false
	}
	title := strings.TrimSpace(matches[2])
	if label := trailingBracketRE.FindStringSubmatch(title); len(label) == 2 && !HasVersionMarker(label[0]) {
		title = strings.TrimSpace(title[:len(title)-len(label[0])])
	}
	return Entry{
		Original: line,
		Artist:   strings.TrimSpace(matches[1]),
		Title:    title,
	}, true
}

// ParseText accepts both normal one-entry-per-line lists and copied YouTube
// descriptions where multiple Markdown timestamp links occur on one line.
func ParseText(text string) []Entry {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	entries := make([]Entry, 0)
	for _, line := range strings.Split(text, "\n") {
		starts := timestampLinkRE.FindAllStringIndex(line, -1)
		if len(starts) == 0 {
			entries = appendSegmentEntries(entries, line)
			continue
		}
		for i, start := range starts {
			end := len(line)
			if i+1 < len(starts) {
				end = starts[i+1][0]
			}
			entries = appendSegmentEntries(entries, line[start[0]:end])
		}
	}
	return entries
}

func appendSegmentEntries(entries []Entry, segment string) []Entry {
	// Some descriptions list two simultaneously mixed tracks at one timestamp.
	for _, part := range strings.Split(segment, " + ") {
		if entry, ok := ParseLine(strings.TrimSpace(part)); ok {
			entries = append(entries, entry)
		}
	}
	return entries
}

// HasVersionMarker reports whether value carries a mix version suffix.
func HasVersionMarker(value string) bool {
	return versionMarkerRE.MatchString(value)
}

// DetectOrientation decides how a whole list is laid out by counting, per
// line, which side carries a mix version marker. A single line is too weak a
// signal to overrule the conventional layout, so the inverted orientation
// needs at least two supporting lines and a plain majority.
func DetectOrientation(entries []Entry) Orientation {
	var artistTitle, titleArtist int
	for _, entry := range entries {
		leftMarked := HasVersionMarker(entry.Artist)
		rightMarked := HasVersionMarker(entry.Title)
		switch {
		case leftMarked && !rightMarked:
			titleArtist++
		case rightMarked && !leftMarked:
			artistTitle++
		}
	}
	if titleArtist >= 2 && titleArtist > artistTitle {
		return TitleArtist
	}
	return ArtistTitle
}

// Swap returns the entry with artist and title exchanged.
func Swap(entry Entry) Entry {
	entry.Artist, entry.Title = entry.Title, entry.Artist
	return entry
}

// Apply normalises entries to the "Artist - Title" convention.
func Apply(entries []Entry, orientation Orientation) []Entry {
	if orientation != TitleArtist {
		return entries
	}
	swapped := make([]Entry, len(entries))
	for i, entry := range entries {
		swapped[i] = Swap(entry)
	}
	return swapped
}
