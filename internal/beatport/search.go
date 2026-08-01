package beatport

import (
	"encoding/json"
	"fmt"
	"net/url"
)

type SearchResults struct {
	Tracks   []Track   `json:"tracks"`
	Releases []Release `json:"releases"`
}

func (b *Beatport) Search(query string) (*SearchResults, error) {
	res, err := b.fetch(
		"GET",
		fmt.Sprintf("/catalog/search/?q=%s&order_by=-publish_date&is_available_for_streaming=true", url.QueryEscape(query)),
		nil,
		"",
	)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	response := &SearchResults{}
	if err = json.NewDecoder(res.Body).Decode(response); err != nil {
		return nil, err
	}
	return response, nil
}

// FindTracks narrows catalog results by artist and track name. It is used as a
// fallback when the general search returns popular but unrelated titles.
func (b *Beatport) FindTracks(artistName, trackName string) (*Paginated[Track], error) {
	params := url.Values{}
	params.Set("artist_name", artistName)
	params.Set("name", trackName)
	params.Set("is_available_for_streaming", "true")
	params.Set("per_page", "50")

	res, err := b.fetch("GET", "/catalog/tracks/?"+params.Encode(), nil, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	response := &Paginated[Track]{}
	if err = json.NewDecoder(res.Body).Decode(response); err != nil {
		return nil, err
	}
	for i := range response.Results {
		response.Results[i].Store = b.store
	}
	return response, nil
}
