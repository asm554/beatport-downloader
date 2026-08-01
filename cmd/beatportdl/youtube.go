package main

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unspok3n/beatportdl/internal/beatport"
)

type youtubeVideoInfo struct {
	Title       string
	Description string
}

var (
	youtubeTracklistLineRegex = regexp.MustCompile(`^\s*(?:\d+\s*[\).\:-]\s*)?(?:\[)?\d{1,2}:\d{2}(?::\d{2})?(?:\])?\s*(?:[-|:]\s*)?(.+?)\s*$`)
	titleTagRegex             = regexp.MustCompile(`(?is)<title>(.*?)</title>`)
	wordRegex                 = regexp.MustCompile(`[a-z0-9]+`)
)

func isYouTubeURL(input string) bool {
	u, err := url.Parse(input)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "youtu.be":
		return true
	default:
		return false
	}
}

func isBeatportOrBeatsourceURL(input string) bool {
	u, err := url.Parse(input)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "www.beatport.com", "api.beatport.com", "www.beatsource.com", "api.beatsource.com":
		return true
	default:
		return false
	}
}

func (app *application) handleYouTubeMix(videoURL string) {
	video, err := fetchYouTubeVideoInfo(videoURL)
	if err != nil {
		app.errorLogWrapper(videoURL, "read youtube metadata", err)
		return
	}

	queries := extractTrackQueries(video.Description)
	if len(queries) == 0 {
		app.infoLogWrapper(videoURL, "no timestamped tracklist found in video description")
		return
	}

	mixDirName := beatport.SanitizePath(video.Title, app.config.WhitespaceCharacter)
	if mixDirName == "" {
		mixDirName = "youtube-mix"
	}

	app.infoLogWrapper(videoURL, fmt.Sprintf("found %d tracklist entries", len(queries)))

	entries := make([]trackListEntry, 0, len(queries))
	for _, query := range queries {
		if entry, ok := parseTrackListLine(query); ok {
			entries = append(entries, entry)
		} else {
			app.infoLogWrapper(videoURL, fmt.Sprintf("tracklist format not recognized: %s", query))
		}
	}
	if len(entries) == 0 {
		app.infoLogWrapper(videoURL, "no usable Artist - Title entries found")
		return
	}

	matches := app.resolvePlaylistEntries(entries)
	fmt.Printf("\nTreffer: %d von %d Tracks. Download startet jetzt.\n", len(matches), len(entries))
	if len(matches) == 0 {
		app.infoLogWrapper(videoURL, "no downloadable beatport tracks found from tracklist")
		return
	}
	app.downloadPlaylistMatches(matches, mixDirName, false)
}

func (app *application) findBestTrackForQuery(query string) (*beatport.Track, int, error) {
	results, err := app.bp.Search(query)
	if err != nil {
		return nil, 0, err
	}
	if len(results.Tracks) == 0 {
		return nil, 0, nil
	}

	queryTokens := tokenizeWords(query)
	bestIndex := 0
	bestScore := -1
	for i := range results.Tracks {
		score := scoreTrackCandidate(queryTokens, results.Tracks[i])
		if score > bestScore {
			bestScore = score
			bestIndex = i
		}
	}

	return &results.Tracks[bestIndex], bestScore, nil
}

func scoreTrackCandidate(queryTokens []string, track beatport.Track) int {
	candidate := strings.ToLower(strings.Join([]string{
		track.Artists.Display(0, ""),
		track.Name.String(),
		track.MixName.String(),
	}, " "))

	score := 0
	for _, token := range queryTokens {
		if strings.Contains(candidate, token) {
			score++
		}
	}
	return score
}

func tokenizeWords(value string) []string {
	lower := strings.ToLower(value)
	matches := wordRegex.FindAllString(lower, -1)
	unique := make(map[string]struct{}, len(matches))
	tokens := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		if _, exists := unique[match]; exists {
			continue
		}
		unique[match] = struct{}{}
		tokens = append(tokens, match)
	}
	return tokens
}

func extractTrackQueries(description string) []string {
	description = strings.ReplaceAll(description, "\r\n", "\n")
	description = strings.ReplaceAll(description, "\r", "\n")

	lines := strings.Split(description, "\n")
	queries := make([]string, 0, len(lines))
	seen := make(map[string]struct{}, len(lines))

	for _, line := range lines {
		matches := youtubeTracklistLineRegex.FindStringSubmatch(strings.TrimSpace(line))
		if len(matches) != 2 {
			continue
		}

		entry := strings.TrimSpace(matches[1])
		entry = strings.TrimLeft(entry, "-:| ")
		entry = strings.Join(strings.Fields(entry), " ")
		if entry == "" {
			continue
		}

		lower := strings.ToLower(entry)
		if _, exists := seen[lower]; exists {
			continue
		}
		seen[lower] = struct{}{}
		queries = append(queries, entry)
	}

	return queries
}

func fetchYouTubeVideoInfo(videoURL string) (*youtubeVideoInfo, error) {
	req, err := http.NewRequest("GET", videoURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("youtube status: %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if err != nil {
		return nil, err
	}
	page := string(body)

	title := extractEscapedJSONValue(page, "title")
	if title == "" {
		title = extractTitleTag(page)
	}
	description := extractEscapedJSONValue(page, "shortDescription")
	if description == "" {
		description = extractEscapedJSONValue(page, "description")
	}

	if title == "" {
		return nil, fmt.Errorf("could not read video title")
	}

	return &youtubeVideoInfo{
		Title:       title,
		Description: description,
	}, nil
}

func extractEscapedJSONValue(content, key string) string {
	pattern := fmt.Sprintf(`"%s":"((?:\\.|[^"\\])*)"`, regexp.QuoteMeta(key))
	re := regexp.MustCompile(pattern)
	match := re.FindStringSubmatch(content)
	if len(match) != 2 {
		return ""
	}

	unquoted, err := strconv.Unquote(`"` + match[1] + `"`)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(unquoted)
}

func extractTitleTag(content string) string {
	matches := titleTagRegex.FindStringSubmatch(content)
	if len(matches) != 2 {
		return ""
	}
	title := strings.TrimSpace(html.UnescapeString(matches[1]))
	title = strings.TrimSuffix(title, " - YouTube")
	return strings.TrimSpace(title)
}
