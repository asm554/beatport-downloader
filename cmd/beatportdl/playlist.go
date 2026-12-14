package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/fatih/color"
	"github.com/vbauerster/mpb/v8"
	"unspok3n/beatportdl/internal/beatport"
	"unspok3n/beatportdl/internal/tracklist"
)

type trackListEntry = tracklist.Entry

type playlistMatch struct {
	Entry trackListEntry
	Track beatport.Track
	Score int
}

func parseTrackListLine(line string) (trackListEntry, bool) {
	return tracklist.ParseLine(line)
}

func readTrackList(path string) ([]trackListEntry, error) {
	var scanner *bufio.Scanner
	if path != "" {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		scanner = bufio.NewScanner(file)
	} else {
		fmt.Println("Trackliste einfügen. Mit einer einzelnen Zeile '.' beenden:")
		scanner = bufio.NewScanner(os.Stdin)
	}

	entries := make([]trackListEntry, 0)
	for scanner.Scan() {
		line := scanner.Text()
		if path == "" && strings.TrimSpace(line) == "." {
			break
		}
		if path == "" {
			candidatePath := normalizeInputPath(line)
			if strings.HasSuffix(strings.ToLower(candidatePath), ".txt") {
				if info, statErr := os.Stat(candidatePath); statErr == nil && !info.IsDir() {
					fmt.Printf("Tracklisten-Datei erkannt: %s\n", candidatePath)
					return readTrackList(candidatePath)
				}
			}
		}
		parsed := tracklist.ParseText(line)
		if len(parsed) == 0 {
			if strings.TrimSpace(line) != "" {
				fmt.Printf("Übersprungen (Format nicht erkannt): %s\n", line)
			}
			continue
		}
		entries = append(entries, parsed...)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}

func normalizeInputPath(value string) string {
	value = strings.Trim(strings.TrimSpace(value), "'\"")
	return strings.ReplaceAll(value, "\\ ", " ")
}

func normalizeMatchText(value string) string {
	value = strings.ToLower(strings.ReplaceAll(value, "&", " and "))
	var out strings.Builder
	space := false
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out.WriteRune(r)
			space = false
		} else if !space {
			out.WriteByte(' ')
			space = true
		}
	}
	return strings.Join(strings.Fields(out.String()), " ")
}

func scoreTrack(entry trackListEntry, track beatport.Track) int {
	targetTitle := normalizeMatchText(entry.Title)
	name := normalizeMatchText(track.Name.String())
	combined := normalizeMatchText(track.Name.String() + " " + track.MixName.String())
	score := 0
	switch {
	case targetTitle == combined:
		score += 100
	case targetTitle == name:
		score += 90
	case strings.Contains(targetTitle, name) || strings.Contains(combined, targetTitle):
		score += 60
	}

	if hasArtistMatch(entry, track) {
		score += 40
	}
	score += preferredMixScore(entry, track)
	return score
}

func preferredMixScore(entry trackListEntry, track beatport.Track) int {
	target := normalizeMatchText(entry.Title)
	mix := normalizeMatchText(track.MixName.String())
	hasRequestedVersion := strings.Contains(target, "remix") ||
		strings.Contains(target, "extended mix") ||
		strings.Contains(target, "original mix") ||
		strings.Contains(target, " dub") ||
		strings.Contains(target, " edit")

	if hasRequestedVersion {
		if mix != "" && strings.Contains(target, mix) {
			return 35
		}
		return 0
	}

	switch {
	case strings.Contains(mix, "extended mix"):
		return 30
	case mix == "extended":
		return 28
	case strings.Contains(mix, "original mix"):
		return 25
	case mix == "original":
		return 23
	case mix == "":
		return 20
	case strings.Contains(mix, "radio"):
		return -10
	case strings.Contains(mix, "remix"):
		return -5
	default:
		return 0
	}
}

func isAutomaticMixChoice(entry trackListEntry, track beatport.Track) bool {
	target := normalizeMatchText(entry.Title)
	mix := normalizeMatchText(track.MixName.String())
	hasRequestedVersion := strings.Contains(target, "remix") ||
		strings.Contains(target, "extended mix") ||
		strings.Contains(target, "original mix") ||
		strings.Contains(target, " dub") ||
		strings.Contains(target, " edit")
	if hasRequestedVersion {
		return mix != "" && strings.Contains(target, mix)
	}
	return mix == "" || mix == "extended" || mix == "original" ||
		strings.Contains(mix, "extended mix") || strings.Contains(mix, "original mix")
}

func canonicalArtistName(value string) string {
	if index := strings.Index(value, "("); index > 0 {
		value = value[:index]
	}
	return normalizeMatchText(value)
}

func hasArtistMatch(entry trackListEntry, track beatport.Track) bool {
	targets := strings.Split(entry.Artist, ",")
	for _, target := range targets {
		target = canonicalArtistName(target)
		if target == "" {
			continue
		}
		for _, artist := range track.Artists {
			candidate := canonicalArtistName(artist.Name)
			if candidate == target || strings.Contains(candidate, target) || strings.Contains(target, candidate) {
				return true
			}
		}
	}
	return false
}

func rankedTracks(entry trackListEntry, tracks []beatport.Track) []playlistMatch {
	matches := make([]playlistMatch, 0, len(tracks))
	seenVersions := make(map[string]struct{})
	for _, track := range tracks {
		versionKey := trackVersionKey(track)
		if _, exists := seenVersions[versionKey]; exists {
			continue
		}
		seenVersions[versionKey] = struct{}{}
		matches = append(matches, playlistMatch{Entry: entry, Track: track, Score: scoreTrack(entry, track)})
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].Score > matches[j].Score })
	return matches
}

func trackVersionKey(track beatport.Track) string {
	artistNames := make([]string, 0, len(track.Artists))
	for _, artist := range track.Artists {
		artistNames = append(artistNames, canonicalArtistName(artist.Name))
	}
	sort.Strings(artistNames)
	return strings.Join(artistNames, ",") + "|" + normalizeMatchText(track.Name.String()) + "|" + normalizeMatchText(track.MixName.String())
}

func unavailableEntry(entry trackListEntry) bool {
	title := normalizeMatchText(entry.Title)
	return title == "id" || strings.Contains(title, "unveroffentlicht") || strings.Contains(title, "unveröffentlicht")
}

func firstArtistName(value string) string {
	if index := strings.Index(value, ","); index >= 0 {
		value = value[:index]
	}
	return strings.TrimSpace(value)
}

func baseTrackTitle(value string) string {
	if index := strings.Index(value, " ("); index >= 0 {
		value = value[:index]
	}
	return strings.TrimSpace(value)
}

func mergeTracks(groups ...[]beatport.Track) []beatport.Track {
	seen := make(map[int64]struct{})
	merged := make([]beatport.Track, 0)
	for _, tracks := range groups {
		for _, track := range tracks {
			if _, exists := seen[track.ID]; exists {
				continue
			}
			seen[track.ID] = struct{}{}
			merged = append(merged, track)
		}
	}
	return merged
}

func (app *application) refreshPlaylistToken() error {
	fmt.Println("\nDer Beatport-Token ist abgelaufen.")
	if runtime.GOOS == "darwin" {
		_ = exec.Command("/usr/bin/open", "https://www.beatport.com/").Run()
		fmt.Println("Bitte einen frischen Bearer-Token kopieren und dann hier Enter drücken.")
		fmt.Print("Weiter mit Enter: ")
		GetLine()
		output, err := exec.Command("/usr/bin/pbpaste").Output()
		if err != nil {
			return fmt.Errorf("Zwischenablage lesen: %w", err)
		}
		_ = exec.Command("/usr/bin/pbcopy").Run()
		token := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(output)), "Bearer "))
		if token == "" {
			return fmt.Errorf("kein Token in der Zwischenablage gefunden")
		}
		app.auth.SetTokenPair(token, "", 0)
		return nil
	}

	fmt.Print("Frischen Bearer-Token eingeben: ")
	token := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(GetLine()), "Bearer "))
	if token == "" {
		return fmt.Errorf("kein Token eingegeben")
	}
	app.auth.SetTokenPair(token, "", 0)
	return nil
}

func (app *application) searchWithTokenRefresh(query string) (*beatport.SearchResults, error) {
	results, err := app.bp.Search(query)
	if !errors.Is(err, beatport.ErrTokenExpired) {
		return results, err
	}
	if err := app.refreshPlaylistToken(); err != nil {
		return nil, err
	}
	return app.bp.Search(query)
}

func (app *application) findTracksWithTokenRefresh(artist, title string) (*beatport.Paginated[beatport.Track], error) {
	results, err := app.bp.FindTracks(artist, title)
	if !errors.Is(err, beatport.ErrTokenExpired) {
		return results, err
	}
	if err := app.refreshPlaylistToken(); err != nil {
		return nil, err
	}
	return app.bp.FindTracks(artist, title)
}

func (app *application) createPlaylistWithTokenRefresh(name string) (*beatport.Playlist, error) {
	playlist, err := app.bp.CreateMyPlaylist(name, false)
	if !errors.Is(err, beatport.ErrTokenExpired) {
		return playlist, err
	}
	if err := app.refreshPlaylistToken(); err != nil {
		return nil, err
	}
	return app.bp.CreateMyPlaylist(name, false)
}

func (app *application) addTrackWithTokenRefresh(playlistID, trackID int64) (*beatport.PlaylistItem, error) {
	item, err := app.bp.AddTrackToMyPlaylist(playlistID, trackID)
	if !errors.Is(err, beatport.ErrTokenExpired) {
		return item, err
	}
	if err := app.refreshPlaylistToken(); err != nil {
		return nil, err
	}
	return app.bp.AddTrackToMyPlaylist(playlistID, trackID)
}

func (app *application) getTrackWithTokenRefresh(trackID int64) (*beatport.Track, error) {
	track, err := app.bp.GetTrack(trackID)
	if !errors.Is(err, beatport.ErrTokenExpired) {
		return track, err
	}
	if err := app.refreshPlaylistToken(); err != nil {
		return nil, err
	}
	return app.bp.GetTrack(trackID)
}

func (app *application) getReleaseWithTokenRefresh(releaseID int64) (*beatport.Release, error) {
	release, err := app.bp.GetRelease(releaseID)
	if !errors.Is(err, beatport.ErrTokenExpired) {
		return release, err
	}
	if err := app.refreshPlaylistToken(); err != nil {
		return nil, err
	}
	return app.bp.GetRelease(releaseID)
}

func (app *application) promptPlaylistDownloadQuality() {
	labels := map[string]string{
		"lossless":   "FLAC 44,1 kHz",
		"high":       "AAC 256 kbit/s",
		"medium":     "AAC 128 kbit/s",
		"medium-hls": "AAC 128 kbit/s (HLS)",
	}
	fmt.Println("\nDownload-Qualität:")
	fmt.Println("1. Lossless – FLAC 44,1 kHz")
	fmt.Println("2. High – AAC 256 kbit/s")
	fmt.Println("3. Medium – AAC 128 kbit/s")
	fmt.Println("4. Medium HLS – AAC 128 kbit/s")
	fmt.Printf("Auswahl (Enter = bisherige Einstellung: %s): ", labels[app.config.Quality])
	switch strings.TrimSpace(GetLine()) {
	case "1":
		app.config.Quality = "lossless"
	case "2":
		app.config.Quality = "high"
	case "3":
		app.config.Quality = "medium"
	case "4":
		app.config.Quality = "medium-hls"
	}
}

func isExpiredTokenMessage(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "access token expired")
}

func (app *application) downloadPlaylistMatches(matches []playlistMatch, playlistName string, promptQuality bool) {
	if promptQuality {
		app.promptPlaylistDownloadQuality()
	}
	downloadsDir := app.config.DownloadsDirectory
	if playlistName != "" {
		name := beatport.SanitizePath(playlistName, app.config.WhitespaceCharacter)
		if name != "" {
			if dir, err := app.createDirectory(downloadsDir, name); err == nil {
				downloadsDir = dir
			}
		}
	}

	manageProgress := app.pbp == nil
	if manageProgress {
		app.pbp = mpb.New(mpb.WithAutoRefresh(), mpb.WithOutput(color.Output))
		app.logWriter = app.pbp
		app.activeFiles = make(map[string]struct{}, len(matches))
		app.resetRunStats()
	}

	for _, match := range matches {
		track, err := app.getTrackWithTokenRefresh(match.Track.ID)
		if err != nil {
			app.errorLogWrapper(match.Entry.Original, "fetch track for download", err)
			continue
		}
		release, err := app.getReleaseWithTokenRefresh(track.Release.ID)
		if err != nil {
			app.errorLogWrapper(match.Entry.Original, "fetch release for download", err)
			continue
		}
		track.Release = *release

		var cover string
		if app.requireCover(true, false) {
			cover, err = app.downloadCover(track.Release.Image, downloadsDir)
			if err != nil {
				app.errorLogWrapper(track.StoreUrl(), "download cover", err)
			}
		}

		err = app.handleTrack(app.bp, track, downloadsDir, cover)
		if isExpiredTokenMessage(err) {
			if refreshErr := app.refreshPlaylistToken(); refreshErr == nil {
				err = app.handleTrack(app.bp, track, downloadsDir, cover)
			} else {
				err = refreshErr
			}
		}
		if err != nil {
			app.errorLogWrapper(track.StoreUrl(), "download track", err)
		}
		os.Remove(cover)
	}
	if manageProgress {
		app.pbp.Shutdown()
		app.printRunStats()
	}
	fmt.Printf("Download-Ordner: %s\n", downloadsDir)
}

func (app *application) trackListDownloadWizard(defaultFile, downloadName string) error {
	listPath := normalizeInputPath(defaultFile)
	if listPath == "" {
		fmt.Print("Pfad zur Tracklisten-Datei (Enter = Liste einfügen): ")
		listPath = normalizeInputPath(GetLine())
	}
	entries, err := readTrackList(listPath)
	if err != nil {
		return fmt.Errorf("Trackliste lesen: %w", err)
	}
	if len(entries) == 0 {
		return fmt.Errorf("keine gültigen Tracks in der Liste gefunden")
	}
	if listPath != "" {
		fileName := strings.TrimSuffix(filepath.Base(listPath), filepath.Ext(listPath))
		if strings.TrimSpace(fileName) != "" {
			downloadName = fileName
		}
	}

	matches := app.resolvePlaylistEntries(entries)
	fmt.Printf("\nTreffer: %d von %d Tracks. Download startet jetzt.\n", len(matches), len(entries))
	if len(matches) == 0 {
		return fmt.Errorf("keine passenden Beatport-Tracks gefunden")
	}
	app.downloadPlaylistMatches(matches, downloadName, false)
	return nil
}

// lookupEntry searches Beatport for a single entry and returns the candidates
// that actually share an artist with it, best match first. The query is
// returned as well so callers can report what was searched for.
func (app *application) lookupEntry(entry trackListEntry) ([]playlistMatch, string, error) {
	query := entry.Artist + " " + entry.Title
	results, err := app.searchWithTokenRefresh(query)
	if err != nil {
		return nil, query, err
	}
	tracks := results.Tracks
	refined, refinedErr := app.findTracksWithTokenRefresh(firstArtistName(entry.Artist), baseTrackTitle(entry.Title))
	if refinedErr == nil {
		tracks = mergeTracks(refined.Results, tracks)
	}

	ranked := make([]playlistMatch, 0, len(tracks))
	for _, match := range rankedTracks(entry, tracks) {
		if hasArtistMatch(entry, match.Track) {
			ranked = append(ranked, match)
		}
	}
	return ranked, query, nil
}

func (app *application) resolvePlaylistEntries(entries []trackListEntry) []playlistMatch {
	// YouTube DJ sets list tracks either way round. Guessing wrong makes
	// hasArtistMatch reject every candidate, so the whole list resolves to
	// zero hits; work out the layout once before searching.
	orientation := tracklist.DetectOrientation(entries)
	if orientation == tracklist.TitleArtist {
		fmt.Printf("Tracklisten-Format erkannt: %s (Artist und Titel werden getauscht)\n", orientation)
	}
	entries = tracklist.Apply(entries, orientation)

	resolved := make([]playlistMatch, 0, len(entries))
	for i, entry := range entries {
		fmt.Printf("[%d/%d] Suche: %s - %s\n", i+1, len(entries), entry.Artist, entry.Title)
		if unavailableEntry(entry) {
			fmt.Println("  → als unveröffentlicht/ID markiert, übersprungen")
			continue
		}

		ranked, query, err := app.lookupEntry(entry)
		if err != nil {
			fmt.Printf("  → Suche fehlgeschlagen (%q): %v\n", query, err)
			continue
		}

		// A mixed list, or a detection that came out wrong, shows up as a
		// single entry with no artist match at all. Retry it the other way
		// round before giving up.
		if len(ranked) == 0 {
			swapped := tracklist.Swap(entry)
			swappedRanked, swappedQuery, swappedErr := app.lookupEntry(swapped)
			if swappedErr == nil && len(swappedRanked) > 0 {
				fmt.Printf("  ↔ Treffer erst mit vertauschtem Artist/Titel: %s - %s\n", swapped.Artist, swapped.Title)
				ranked, query = swappedRanked, swappedQuery
			}
		}

		if len(ranked) == 0 {
			fmt.Printf("  → kein Beatport-Treffer (gesucht: %q)\n", query)
			continue
		}

		best := ranked[0]
		resolved = append(resolved, best)
		fmt.Printf("  ✓ automatisch: %s - %s (%s)\n", best.Track.Artists.Display(10, ""), best.Track.Name.String(), best.Track.MixName.String())
	}
	return resolved
}

func (app *application) playlistWizard(defaultFile, defaultName string, defaultID int64) error {
	playlistID := defaultID
	playlistName := strings.TrimSpace(defaultName)
	if playlistID == 0 && playlistName == "" {
		fmt.Print("Vorhandene Playlist-ID (Enter = neue Playlist): ")
		idInput := strings.TrimSpace(GetLine())
		if idInput != "" {
			parsedID, err := strconv.ParseInt(idInput, 10, 64)
			if err != nil || parsedID <= 0 {
				return fmt.Errorf("ungültige Playlist-ID: %s", idInput)
			}
			playlistID = parsedID
		}
	}
	if playlistID == 0 {
		if playlistName == "" {
			fmt.Print("Name der neuen Playlist: ")
			playlistName = strings.TrimSpace(GetLine())
		}
		if playlistName == "" {
			return fmt.Errorf("Playlist-Name darf nicht leer sein")
		}
	}

	listPath := strings.TrimSpace(defaultFile)
	if listPath == "" {
		fmt.Print("Pfad zur Tracklisten-Datei (Enter = Liste einfügen): ")
		listPath = normalizeInputPath(GetLine())
	}
	entries, err := readTrackList(listPath)
	if err != nil {
		return fmt.Errorf("Trackliste lesen: %w", err)
	}
	if len(entries) == 0 {
		return fmt.Errorf("keine gültigen Tracks in der Liste gefunden")
	}

	matches := app.resolvePlaylistEntries(entries)
	if len(matches) == 0 {
		return fmt.Errorf("keine eindeutigen Beatport-Tracks gefunden")
	}
	fmt.Printf("\n%d von %d Tracks sind bereit. Jetzt zur Playlist hinzufügen? [j/N]: ", len(matches), len(entries))
	confirm := strings.ToLower(strings.TrimSpace(GetLine()))
	if confirm != "j" && confirm != "ja" && confirm != "y" && confirm != "yes" {
		fmt.Println("Abgebrochen. Es wurde nichts geändert.")
		return nil
	}

	if playlistID == 0 {
		playlist, err := app.createPlaylistWithTokenRefresh(playlistName)
		if err != nil {
			return fmt.Errorf("Playlist erstellen: %w", err)
		}
		playlistID = playlist.ID
		fmt.Printf("Playlist erstellt: %s (ID %d, privat)\n", playlist.Name, playlist.ID)
	}

	added := 0
	for _, match := range matches {
		if _, err := app.addTrackWithTokenRefresh(playlistID, match.Track.ID); err != nil {
			fmt.Printf("✗ %s - %s: %v\n", match.Entry.Artist, match.Entry.Title, err)
			continue
		}
		added++
		fmt.Printf("✓ %s - %s\n", match.Track.Artists.Display(10, ""), match.Track.Name.String())
	}
	fmt.Printf("\nFertig: %d Tracks hinzugefügt. Playlist: https://www.beatport.com/de/library/playlists/%d\n", added, playlistID)
	app.downloadPlaylistMatches(matches, playlistName, true)
	return nil
}
