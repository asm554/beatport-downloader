package beatport

import (
	"errors"
	"testing"
)

func TestParseURL(t *testing.T) {
	b := &Beatport{}
	tests := []struct {
		name     string
		url      string
		linkType LinkType
		id       int64
	}{
		{"localized chart", "https://www.beatport.com/de/chart/example/898299", ChartLink, 898299},
		{"track", "https://www.beatport.com/track/example/29485765", TrackLink, 29485765},
		{"api track", "https://api.beatport.com/v4/catalog/tracks/29485765/", TrackLink, 29485765},
		{"playlist", "https://www.beatport.com/library/playlists/12345", PlaylistLink, 12345},
		{"localized playlist", "https://www.beatport.com/de/library/playlists/12345", PlaylistLink, 12345},
		{"redirected playlist", "https://www.beatport.com/?next=%2Flibrary%2Fplaylists%2F12345", PlaylistLink, 12345},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			link, err := b.ParseUrl(tt.url)
			if err != nil {
				t.Fatalf("ParseUrl() error = %v", err)
			}
			if link.Type != tt.linkType || link.ID != tt.id {
				t.Fatalf("ParseUrl() = type %q, id %d; want type %q, id %d", link.Type, link.ID, tt.linkType, tt.id)
			}
		})
	}
}

func TestParseURLRejectsUnsupportedAndIncompletePages(t *testing.T) {
	b := &Beatport{}

	if _, err := b.ParseUrl("https://www.beatport.com/genre/deep-house/12/hype-100"); !errors.Is(err, ErrUnsupportedGenre) {
		t.Fatalf("genre URL error = %v; want ErrUnsupportedGenre", err)
	}

	if _, err := b.ParseUrl("https://www.beatport.com/library"); !errors.Is(err, ErrInvalidUrl) {
		t.Fatalf("incomplete library URL error = %v; want ErrInvalidUrl", err)
	}
}
